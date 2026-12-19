package order_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/clock"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/order"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/pickup"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/testdb"
)

var (
	tdb     *testdb.DB
	startUp error
)

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	tdb, startUp = testdb.Start(ctx)
	cancel()
	code := m.Run()
	if tdb != nil {
		tdb.Close()
	}
	os.Exit(code)
}

// fixture is one canteen with one vendor, a few students, menu items and a slot.
type fixture struct {
	t        *testing.T
	ctx      context.Context
	q        *db.Queries
	svc      *order.Service
	loc      *time.Location
	coder    *pickup.Coder
	vendor   db.Vendor
	owner    db.User
	students []db.User
}

func setup(t *testing.T, students int) *fixture {
	t.Helper()
	if startUp != nil {
		t.Skipf("no test database: %v", startUp)
	}
	tdb.Reset(t)
	ctx := context.Background()
	loc := testdb.MiddayZone()
	coder := pickup.NewCoder([]byte("test-pickup-secret-123"))
	f := &fixture{
		t: t, ctx: ctx, q: db.New(tdb.Pool), loc: loc, coder: coder,
		svc: order.NewService(tdb.Pool, coder, realtime.NewHub(), loc, slog.New(slog.NewTextHandler(io.Discard, nil))),
	}
	canteen := must(f.q.CreateCanteen(ctx, db.CreateCanteenParams{Name: "Kantin Pusat", Location: "Gedung A"}))(t)
	f.owner = must(f.q.CreateUser(ctx, db.CreateUserParams{Name: "Bu Sri", Email: "sri@test", PasswordHash: "x", Role: db.UserRoleVendor}))(t)
	f.vendor = must(f.q.CreateVendor(ctx, db.CreateVendorParams{CanteenID: canteen.ID, OwnerUserID: f.owner.ID, Name: "Warung Bu Sri"}))(t)
	for i := 0; i < students; i++ {
		u := must(f.q.CreateUser(ctx, db.CreateUserParams{
			Name: fmt.Sprintf("Student %d", i), Email: fmt.Sprintf("s%d@test", i), PasswordHash: "x", Role: db.UserRoleStudent,
		}))(t)
		f.students = append(f.students, u)
	}
	return f
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (f *fixture) item(name string, price, stock int32) db.MenuItem {
	return must(f.q.CreateMenuItem(f.ctx, db.CreateMenuItemParams{
		VendorID: f.vendor.ID, Name: name, Price: price, DailyStock: stock,
		StockDate: clock.LocalDate(time.Now(), f.loc), IsAvailable: true,
	}))(f.t)
}

// slot creates a slot starting `in` from now.
func (f *fixture) slot(in time.Duration, capacity int32) db.PickupSlot {
	start := time.Now().Add(in).Truncate(time.Minute)
	return must(f.q.CreateSlot(f.ctx, db.CreateSlotParams{
		VendorID: f.vendor.ID, StartsAt: start, EndsAt: start.Add(15 * time.Minute), Capacity: capacity,
	}))(f.t)
}

func (f *fixture) place(student db.User, key string, slot db.PickupSlot, items ...order.ItemInput) (order.View, bool, error) {
	return f.svc.Create(f.ctx, order.CreateInput{UserID: student.ID, IdempotencyKey: key, SlotID: slot.ID, Items: items})
}

func isCode(err error, code string) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == code
}

// The headline test: 50 students press "Order" at the same moment for a slot
// that holds 10. Exactly 10 must succeed and the slot must never overbook.
func TestConcurrentOrdersNeverOverbookSlot(t *testing.T) {
	const students, capacity = 50, 10
	f := setup(t, students)
	nasi := f.item("Nasi Goreng", 15000, 1000)
	slot := f.slot(time.Hour, capacity)

	var ok, full, other atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, s := range f.students {
		wg.Add(1)
		go func(s db.User) {
			defer wg.Done()
			<-start
			_, _, err := f.place(s, uuid.NewString(), slot, order.ItemInput{MenuItemID: nasi.ID, Quantity: 1})
			switch {
			case err == nil:
				ok.Add(1)
			case isCode(err, "SLOT_FULL"):
				full.Add(1)
			default:
				other.Add(1)
				t.Errorf("unexpected error: %v", err)
			}
		}(s)
	}
	close(start)
	wg.Wait()

	got := must(f.q.GetSlot(f.ctx, slot.ID))(t)
	item := must(f.q.GetMenuItem(f.ctx, nasi.ID))(t)
	t.Logf("%d concurrent orders for capacity %d: %d placed, %d SLOT_FULL, booked_count=%d", students, capacity, ok.Load(), full.Load(), got.BookedCount)
	if ok.Load() != capacity || full.Load() != students-capacity || other.Load() != 0 {
		t.Fatalf("placed=%d full=%d other=%d, want %d/%d/0", ok.Load(), full.Load(), other.Load(), capacity, students-capacity)
	}
	if got.BookedCount != capacity {
		t.Fatalf("booked_count = %d, want %d", got.BookedCount, capacity)
	}
	if item.StockLeft != 1000-capacity {
		t.Fatalf("stock_left = %d, want %d (failed orders must not take stock)", item.StockLeft, 1000-capacity)
	}
}

// 30 students race for 7 portions. Exactly 7 succeed, and every failed order
// gives its slot seat back because everything runs in one transaction.
func TestConcurrentOrdersNeverOversellStock(t *testing.T) {
	const students, stock = 30, 7
	f := setup(t, students)
	ayam := f.item("Ayam Geprek", 18000, stock)
	slot := f.slot(time.Hour, 100)

	var ok, out atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, s := range f.students {
		wg.Add(1)
		go func(s db.User) {
			defer wg.Done()
			<-start
			_, _, err := f.place(s, uuid.NewString(), slot, order.ItemInput{MenuItemID: ayam.ID, Quantity: 1})
			switch {
			case err == nil:
				ok.Add(1)
			case isCode(err, "OUT_OF_STOCK"):
				out.Add(1)
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(s)
	}
	close(start)
	wg.Wait()

	item := must(f.q.GetMenuItem(f.ctx, ayam.ID))(t)
	sl := must(f.q.GetSlot(f.ctx, slot.ID))(t)
	t.Logf("%d concurrent orders for %d portions: %d placed, %d OUT_OF_STOCK", students, stock, ok.Load(), out.Load())
	if ok.Load() != stock || out.Load() != students-stock {
		t.Fatalf("placed=%d out=%d, want %d/%d", ok.Load(), out.Load(), stock, students-stock)
	}
	if item.StockLeft != 0 || sl.BookedCount != stock {
		t.Fatalf("stock_left=%d booked=%d, want 0/%d", item.StockLeft, sl.BookedCount, stock)
	}
}

func TestIdempotentRetryReturnsSameOrder(t *testing.T) {
	f := setup(t, 1)
	s := f.students[0]
	es := f.item("Es Teh", 4000, 50)
	slot := f.slot(time.Hour, 10)
	it := order.ItemInput{MenuItemID: es.ID, Quantity: 2}

	first, created, err := f.place(s, "checkout-1", slot, it)
	if err != nil || !created {
		t.Fatalf("first: created=%v err=%v", created, err)
	}
	again, created, err := f.place(s, "checkout-1", slot, it)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("retry: created=%v id=%v err=%v, want same order %v", created, again.ID, err, first.ID)
	}
	if _, _, err := f.place(s, "checkout-1", slot, order.ItemInput{MenuItemID: es.ID, Quantity: 3}); !isCode(err, "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("different body with same key: err=%v, want IDEMPOTENCY_CONFLICT", err)
	}
	if got := must(f.q.GetSlot(f.ctx, slot.ID))(t).BookedCount; got != 1 {
		t.Fatalf("booked_count = %d, want 1", got)
	}
}

// A flaky connection can fire the same request several times at once.
func TestConcurrentRetriesCreateOneOrder(t *testing.T) {
	f := setup(t, 1)
	s := f.students[0]
	es := f.item("Es Jeruk", 5000, 50)
	slot := f.slot(time.Hour, 10)

	ids := make(chan uuid.UUID, 10)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			v, _, err := f.place(s, "same-key", slot, order.ItemInput{MenuItemID: es.ID, Quantity: 1})
			if err != nil {
				t.Errorf("retry %v", err)
				return
			}
			ids <- v.ID
		}()
	}
	close(start)
	wg.Wait()
	close(ids)
	var first uuid.UUID
	for id := range ids {
		if first == uuid.Nil {
			first = id
		} else if id != first {
			t.Fatalf("got two different orders %v and %v", first, id)
		}
	}
	if got := must(f.q.GetSlot(f.ctx, slot.ID))(t).BookedCount; got != 1 {
		t.Fatalf("booked_count = %d, want 1", got)
	}
	if got := must(f.q.GetMenuItem(f.ctx, es.ID))(t).StockLeft; got != 49 {
		t.Fatalf("stock_left = %d, want 49", got)
	}
}

func TestClosedPreorderAndClosedSlotAreRejected(t *testing.T) {
	f := setup(t, 1)
	s := f.students[0]
	soto := f.item("Soto", 12000, 20)
	slot := f.slot(time.Hour, 10)

	// Vendor presses "close pre-order" because walk-in customers bought it all.
	_, err := f.q.UpdateMenuItem(f.ctx, db.UpdateMenuItemParams{ID: soto.ID, VendorID: f.vendor.ID, IsAvailable: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.place(s, "k1", slot, order.ItemInput{MenuItemID: soto.ID, Quantity: 1}); !isCode(err, "ITEM_UNAVAILABLE") {
		t.Fatalf("closed item: err=%v, want ITEM_UNAVAILABLE", err)
	}
	if got := must(f.q.GetSlot(f.ctx, slot.ID))(t).BookedCount; got != 0 {
		t.Fatalf("rejected order must not keep a slot seat, booked=%d", got)
	}

	soon := f.slot(5*time.Minute, 10)
	bakso := f.item("Bakso", 13000, 20)
	if _, _, err := f.place(s, "k2", soon, order.ItemInput{MenuItemID: bakso.ID, Quantity: 1}); !isCode(err, "SLOT_CLOSED") {
		t.Fatalf("slot starting in 5 minutes: err=%v, want SLOT_CLOSED", err)
	}
}

func TestCancelGivesBackSeatAndStock(t *testing.T) {
	f := setup(t, 2)
	mie := f.item("Mie Ayam", 12000, 5)
	slot := f.slot(time.Hour, 1)

	v, _, err := f.place(f.students[0], "k", slot, order.ItemInput{MenuItemID: mie.ID, Quantity: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.place(f.students[1], "k", slot, order.ItemInput{MenuItemID: mie.ID, Quantity: 1}); !isCode(err, "SLOT_FULL") {
		t.Fatalf("err=%v, want SLOT_FULL", err)
	}
	if _, err := f.svc.Cancel(f.ctx, f.students[1].ID, v.ID); !isCode(err, "NOT_FOUND") {
		t.Fatalf("another student cancelling: err=%v, want NOT_FOUND", err)
	}
	c, err := f.svc.Cancel(f.ctx, f.students[0].ID, v.ID)
	if err != nil || c.Status != db.OrderStatusCANCELLED {
		t.Fatalf("cancel: %v %v", c.Status, err)
	}
	if c.PickupCode != "" {
		t.Fatal("a cancelled order must not expose its pickup code")
	}
	if got := must(f.q.GetMenuItem(f.ctx, mie.ID))(t).StockLeft; got != 5 {
		t.Fatalf("stock_left = %d, want 5 after cancel", got)
	}
	if _, _, err := f.place(f.students[1], "k", slot, order.ItemInput{MenuItemID: mie.ID, Quantity: 1}); err != nil {
		t.Fatalf("seat should be free again: %v", err)
	}
}

func TestVendorFlowAndPickupVerification(t *testing.T) {
	f := setup(t, 1)
	s := f.students[0]
	nasi := f.item("Nasi Uduk", 10000, 10)
	slot := f.slot(time.Hour, 10)
	v, _, err := f.place(s, "k", slot, order.ItemInput{MenuItemID: nasi.ID, Quantity: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v.PickupCode == "" || v.PickupCode != f.coder.Code(v.ID) {
		t.Fatal("owner should receive the pickup code")
	}

	// Not ready yet: the code is refused.
	if _, err := f.svc.VerifyPickup(f.ctx, f.vendor.ID, f.owner.ID, v.PickupCode); !isCode(err, "ORDER_NOT_READY") {
		t.Fatalf("verify before ready: err=%v, want ORDER_NOT_READY", err)
	}
	if _, err := f.svc.VendorSetStatus(f.ctx, f.vendor.ID, f.owner.ID, v.ID, db.OrderStatusPREPARING); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Cancel(f.ctx, s.ID, v.ID); !isCode(err, "INVALID_STATUS_TRANSITION") {
		t.Fatalf("student cancelling while PREPARING: err=%v", err)
	}
	if _, err := f.svc.VendorSetStatus(f.ctx, f.vendor.ID, f.owner.ID, v.ID, db.OrderStatusREADY); err != nil {
		t.Fatal(err)
	}

	// Another vendor cannot collect it.
	otherOwner := must(f.q.CreateUser(f.ctx, db.CreateUserParams{Name: "x", Email: "x@test", PasswordHash: "x", Role: db.UserRoleVendor}))(t)
	other := must(f.q.CreateVendor(f.ctx, db.CreateVendorParams{CanteenID: f.vendor.CanteenID, OwnerUserID: otherOwner.ID, Name: "Other"}))(t)
	if _, err := f.svc.VerifyPickup(f.ctx, other.ID, otherOwner.ID, v.PickupCode); !isCode(err, "INVALID_PICKUP_CODE") {
		t.Fatalf("other vendor: err=%v, want INVALID_PICKUP_CODE", err)
	}

	picked, err := f.svc.VerifyPickup(f.ctx, f.vendor.ID, f.owner.ID, v.PickupCode)
	if err != nil || picked.Status != db.OrderStatusPICKEDUP {
		t.Fatalf("verify: %v %v", picked.Status, err)
	}
	if picked.CustomerName != s.Name || picked.PickupCode != "" {
		t.Fatalf("vendor view should name the customer and hide the code, got %q / %q", picked.CustomerName, picked.PickupCode)
	}
	if _, err := f.svc.VerifyPickup(f.ctx, f.vendor.ID, f.owner.ID, v.PickupCode); !isCode(err, "ALREADY_PICKED_UP") {
		t.Fatalf("second scan: err=%v, want ALREADY_PICKED_UP", err)
	}
	events := must(f.svc.Events(f.ctx, v.ID))(t)
	if len(events) != 4 {
		t.Fatalf("audit trail has %d events, want 4 (PLACED, PREPARING, READY, PICKED_UP)", len(events))
	}
}

func TestShortCodeFallback(t *testing.T) {
	f := setup(t, 1)
	nasi := f.item("Nasi Kuning", 10000, 10)
	slot := f.slot(time.Hour, 10)
	v, _, _ := f.place(f.students[0], "k", slot, order.ItemInput{MenuItemID: nasi.ID, Quantity: 1})
	if _, err := f.svc.VendorSetStatus(f.ctx, f.vendor.ID, f.owner.ID, v.ID, db.OrderStatusREADY); err != nil {
		t.Fatal(err)
	}
	picked, err := f.svc.VerifyPickup(f.ctx, f.vendor.ID, f.owner.ID, " "+v.PickupShort[:3]+"-"+v.PickupShort[3:]+" ")
	if err != nil || picked.Status != db.OrderStatusPICKEDUP {
		t.Fatalf("short code: %v %v", picked.Status, err)
	}
}

func TestMaintenanceExpiresAndCancelsStaleOrders(t *testing.T) {
	f := setup(t, 2)
	nasi := f.item("Nasi Pecel", 10000, 10)
	slot := f.slot(time.Hour, 10)
	placed, _, _ := f.place(f.students[0], "a", slot, order.ItemInput{MenuItemID: nasi.ID, Quantity: 2})
	ready, _, _ := f.place(f.students[1], "b", slot, order.ItemInput{MenuItemID: nasi.ID, Quantity: 1})
	if _, err := f.svc.VendorSetStatus(f.ctx, f.vendor.ID, f.owner.ID, ready.ID, db.OrderStatusREADY); err != nil {
		t.Fatal(err)
	}

	// Pretend the slot ended an hour ago.
	_, err := tdb.Pool.Exec(f.ctx, `UPDATE pickup_slots SET starts_at = now() - interval '75 minutes', ends_at = now() - interval '60 minutes' WHERE id = $1`, slot.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // running twice must be harmless
		if err := f.svc.RunMaintenance(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := must(f.q.GetOrder(f.ctx, placed.ID))(t).Status; got != db.OrderStatusCANCELLED {
		t.Fatalf("stale PLACED order is %s, want CANCELLED", got)
	}
	if got := must(f.q.GetOrder(f.ctx, ready.ID))(t).Status; got != db.OrderStatusEXPIRED {
		t.Fatalf("uncollected READY order is %s, want EXPIRED", got)
	}
	// 10 - 2 - 1 = 7; the cancelled 2 come back, the expired 1 (already cooked) does not.
	if got := must(f.q.GetMenuItem(f.ctx, nasi.ID))(t).StockLeft; got != 9 {
		t.Fatalf("stock_left = %d, want 9", got)
	}
}

func boolPtr(b bool) pgtype.Bool { return pgtype.Bool{Bool: b, Valid: true} }
