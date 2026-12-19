package order

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/apperr"
)

const (
	maxQtyPerItem   = 10
	maxDistinctItem = 20
	maxNoteLen      = 200
)

type ItemInput struct {
	MenuItemID uuid.UUID `json:"menu_item_id"`
	Quantity   int       `json:"quantity"`
}

type CreateInput struct {
	UserID         uuid.UUID
	IdempotencyKey string
	SlotID         uuid.UUID   `json:"slot_id"`
	Items          []ItemInput `json:"items"`
	Note           string      `json:"note"`
}

// normalize validates the request, merges duplicate items and sorts them by
// id. Sorting matters: every transaction locks menu rows in the same order,
// which rules out deadlocks between two orders for the same items.
func normalize(in CreateInput) (CreateInput, error) {
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" || len(key) > 100 {
		return in, apperr.Validation("Idempotency-Key header is required (max 100 characters)")
	}
	if in.SlotID == uuid.Nil {
		return in, apperr.Validation("slot_id is required")
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > maxNoteLen {
		return in, apperr.Validation(fmt.Sprintf("note is longer than %d characters", maxNoteLen))
	}
	if len(in.Items) == 0 {
		return in, apperr.Validation("order needs at least one item")
	}
	merged := map[uuid.UUID]int{}
	for _, it := range in.Items {
		if it.MenuItemID == uuid.Nil || it.Quantity < 1 {
			return in, apperr.Validation("each item needs menu_item_id and a quantity of at least 1")
		}
		merged[it.MenuItemID] += it.Quantity
	}
	if len(merged) > maxDistinctItem {
		return in, apperr.Validation("too many different items in one order")
	}
	items := make([]ItemInput, 0, len(merged))
	for id, q := range merged {
		if q > maxQtyPerItem {
			return in, apperr.Validation(fmt.Sprintf("quantity per item is at most %d", maxQtyPerItem))
		}
		items = append(items, ItemInput{MenuItemID: id, Quantity: q})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].MenuItemID.String() < items[j].MenuItemID.String() })
	in.IdempotencyKey = key
	in.Items = items
	return in, nil
}

// requestHash fingerprints a normalized request so a retried request with the
// same Idempotency-Key can be told apart from a different one.
func requestHash(in CreateInput) []byte {
	var b strings.Builder
	b.WriteString(in.SlotID.String())
	for _, it := range in.Items {
		fmt.Fprintf(&b, "|%s:%d", it.MenuItemID, it.Quantity)
	}
	b.WriteString("|" + in.Note)
	sum := sha256.Sum256([]byte(b.String()))
	return sum[:]
}
