package order

import (
	"testing"

	"github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"
)

func TestCanTransition(t *testing.T) {
	cases := []struct {
		actor    Actor
		from, to db.OrderStatus
		want     bool
	}{
		{ActorStudent, db.OrderStatusPLACED, db.OrderStatusCANCELLED, true},
		{ActorStudent, db.OrderStatusPREPARING, db.OrderStatusCANCELLED, false},
		{ActorStudent, db.OrderStatusPLACED, db.OrderStatusREADY, false},
		{ActorVendor, db.OrderStatusPLACED, db.OrderStatusPREPARING, true},
		{ActorVendor, db.OrderStatusPREPARING, db.OrderStatusREADY, true},
		{ActorVendor, db.OrderStatusPLACED, db.OrderStatusREADY, true},
		{ActorVendor, db.OrderStatusREADY, db.OrderStatusPICKEDUP, true},
		{ActorVendor, db.OrderStatusREADY, db.OrderStatusPLACED, false},
		{ActorVendor, db.OrderStatusPICKEDUP, db.OrderStatusREADY, false},
		{ActorVendor, db.OrderStatusCANCELLED, db.OrderStatusPREPARING, false},
		{ActorSystem, db.OrderStatusREADY, db.OrderStatusEXPIRED, true},
		{ActorSystem, db.OrderStatusPREPARING, db.OrderStatusEXPIRED, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.actor, c.from, c.to); got != c.want {
			t.Errorf("CanTransition(%d, %s, %s) = %v, want %v", c.actor, c.from, c.to, got, c.want)
		}
	}
}
