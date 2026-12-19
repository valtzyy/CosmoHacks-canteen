package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/auth"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/catalog"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/config"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/httpapi"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/order"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/pickup"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/realtime"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/seed"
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

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c *client) do(method, path string, body any, headers map[string]string) (int, map[string]any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

// TestOrderFlowOverHTTP checks the wiring the judges will see: auth, roles,
// status codes for retries and conflicts, and the pickup code round trip.
func TestOrderFlowOverHTTP(t *testing.T) {
	if startUp != nil {
		t.Skipf("no test database: %v", startUp)
	}
	tdb.Reset(t)
	ctx := context.Background()
	loc := testdb.MiddayZone()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := seed.Run(ctx, tdb.Pool, loc, log); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Location: loc, CORSOrigin: "*"}
	hub := realtime.NewHub()
	orders := order.NewService(tdb.Pool, pickup.NewCoder([]byte("test-pickup-secret-123")), hub, loc, log)
	srv := httpapi.NewServer(cfg, tdb.Pool, orders, catalog.NewService(tdb.Pool, loc),
		auth.NewIssuer([]byte("test-jwt-secret-1234567"), time.Hour, time.Hour), hub, log)
	ts := httptest.NewServer(srv.Routes())
	defer ts.Close()

	login := func(email, pw string) *client {
		c := &client{t: t, base: ts.URL + "/api/v1"}
		code, body := c.do("POST", "/auth/login", map[string]string{"email": email, "password": pw}, nil)
		if code != 200 {
			t.Fatalf("login %s: %d %v", email, code, body)
		}
		c.token = body["access_token"].(string)
		return c
	}
	student := login("andi@student.test", seed.StudentPassword)
	vendor := login("sri@canteen.test", seed.VendorPassword)

	if code, _ := (&client{t: t, base: ts.URL + "/api/v1"}).do("GET", "/orders", nil, nil); code != 401 {
		t.Fatalf("no token: %d, want 401", code)
	}
	if code, _ := vendor.do("GET", "/orders", nil, nil); code != 403 {
		t.Fatalf("vendor on student route: %d, want 403", code)
	}

	_, vendors := student.do("GET", "/vendors", nil, nil)
	var vendorID string
	for _, v := range vendors["vendors"].([]any) {
		if v.(map[string]any)["name"] == "Warung Bu Sri" {
			vendorID = v.(map[string]any)["id"].(string)
		}
	}
	_, menu := student.do("GET", "/vendors/"+vendorID+"/menu", nil, nil)
	itemID := menu["menu_items"].([]any)[0].(map[string]any)["id"].(string)
	_, slots := student.do("GET", "/vendors/"+vendorID+"/slots", nil, nil)
	var slotID string
	for _, s := range slots["slots"].([]any) {
		if s.(map[string]any)["orderable"] == true {
			slotID = s.(map[string]any)["id"].(string)
			break
		}
	}
	if slotID == "" {
		t.Fatal("seed should create orderable slots for today")
	}

	body := map[string]any{"slot_id": slotID, "items": []map[string]any{{"menu_item_id": itemID, "quantity": 1}}}
	key := map[string]string{"Idempotency-Key": "http-test-1"}
	code, first := student.do("POST", "/orders", body, key)
	if code != 201 {
		t.Fatalf("create: %d %v", code, first)
	}
	code, again := student.do("POST", "/orders", body, key)
	if code != 200 || again["created"] != false {
		t.Fatalf("retry: %d %v, want 200 created=false", code, again)
	}
	body["note"] = "different"
	if code, res := student.do("POST", "/orders", body, key); code != 409 || errCode(res) != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("conflict: %d %v", code, res)
	}

	o := first["order"].(map[string]any)
	id, pickupCode := o["id"].(string), o["pickup_code"].(string)
	if code, res := vendor.do("POST", "/vendor/orders/"+id+"/status", map[string]string{"status": "READY"}, nil); code != 200 {
		t.Fatalf("mark ready: %d %v", code, res)
	}
	if code, res := vendor.do("POST", "/vendor/pickup/verify", map[string]string{"code": pickupCode}, nil); code != 200 {
		t.Fatalf("verify: %d %v", code, res)
	}
	if code, res := vendor.do("POST", "/vendor/pickup/verify", map[string]string{"code": pickupCode}, nil); code != 409 || errCode(res) != "ALREADY_PICKED_UP" {
		t.Fatalf("second verify: %d %v", code, res)
	}
	if code, res := student.do("GET", "/orders/"+id, nil, nil); code != 200 || res["order"].(map[string]any)["status"] != "PICKED_UP" {
		t.Fatalf("final status: %d %v", code, res)
	}
}
