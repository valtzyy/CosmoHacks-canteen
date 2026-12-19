package catalog

import (
	"testing"
	"time"
)

func TestGenerateSlotTimes(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	got, err := GenerateSlotTimes(BulkSlotsInput{Date: "2026-12-21", From: "10:00", To: "11:00", StepMinutes: 15}, loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d slots, want 4", len(got))
	}
	if got[0].Start.Format("15:04") != "10:00" || got[3].End.Format("15:04") != "11:00" {
		t.Fatalf("unexpected bounds %v .. %v", got[0].Start, got[3].End)
	}
	if got[0].Start.UTC().Hour() != 3 {
		t.Fatalf("10:00 WIB should be 03:00 UTC, got %v", got[0].Start.UTC())
	}
}

func TestGenerateSlotTimesDropsPartialLastSlot(t *testing.T) {
	loc := time.UTC
	got, err := GenerateSlotTimes(BulkSlotsInput{Date: "2026-12-21", From: "10:00", To: "10:40", StepMinutes: 15}, loc)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d slots, err %v; want 2", len(got), err)
	}
}

func TestGenerateSlotTimesValidation(t *testing.T) {
	bad := []BulkSlotsInput{
		{Date: "21-12-2026", From: "10:00", To: "11:00"},
		{Date: "2026-12-21", From: "11:00", To: "10:00"},
		{Date: "2026-12-21", From: "10:00", To: "10:10", StepMinutes: 15},
		{Date: "2026-12-21", From: "10:00", To: "11:00", StepMinutes: 1},
		{Date: "2026-12-21", From: "ten", To: "11:00"},
	}
	for i, in := range bad {
		if _, err := GenerateSlotTimes(in, time.UTC); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}
