package order

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
)

func TestNormalizeMergesAndSorts(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	in := CreateInput{IdempotencyKey: " k1 ", SlotID: uuid.New(), Items: []ItemInput{
		{MenuItemID: a, Quantity: 2}, {MenuItemID: b, Quantity: 1}, {MenuItemID: a, Quantity: 3},
	}}
	out, err := normalize(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.IdempotencyKey != "k1" {
		t.Fatalf("got %+v", out)
	}
	if out.Items[0].MenuItemID.String() > out.Items[1].MenuItemID.String() {
		t.Fatal("items must be sorted by id")
	}
	for _, it := range out.Items {
		if it.MenuItemID == a && it.Quantity != 5 {
			t.Fatalf("merged quantity = %d, want 5", it.Quantity)
		}
	}
}

func TestNormalizeRejectsBadInput(t *testing.T) {
	slot, item := uuid.New(), uuid.New()
	bad := []CreateInput{
		{SlotID: slot, Items: []ItemInput{{MenuItemID: item, Quantity: 1}}},                                                       // no key
		{IdempotencyKey: "k", Items: []ItemInput{{MenuItemID: item, Quantity: 1}}},                                                // no slot
		{IdempotencyKey: "k", SlotID: slot},                                                                                       // no items
		{IdempotencyKey: "k", SlotID: slot, Items: []ItemInput{{MenuItemID: item, Quantity: 0}}},                                  // zero qty
		{IdempotencyKey: "k", SlotID: slot, Items: []ItemInput{{MenuItemID: item, Quantity: 6}, {MenuItemID: item, Quantity: 5}}}, // merged > 10
	}
	for i, in := range bad {
		if _, err := normalize(in); err == nil {
			t.Errorf("case %d: expected a validation error", i)
		}
	}
}

func TestRequestHashIgnoresItemOrderButNotContent(t *testing.T) {
	slot, a, b := uuid.New(), uuid.New(), uuid.New()
	x, _ := normalize(CreateInput{IdempotencyKey: "k", SlotID: slot, Items: []ItemInput{{a, 1}, {b, 2}}})
	y, _ := normalize(CreateInput{IdempotencyKey: "k", SlotID: slot, Items: []ItemInput{{b, 2}, {a, 1}}})
	z, _ := normalize(CreateInput{IdempotencyKey: "k", SlotID: slot, Items: []ItemInput{{a, 1}, {b, 3}}})
	if !bytes.Equal(requestHash(x), requestHash(y)) {
		t.Fatal("same items in a different order must hash the same")
	}
	if bytes.Equal(requestHash(x), requestHash(z)) {
		t.Fatal("different quantities must hash differently")
	}
}
