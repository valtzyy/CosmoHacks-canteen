package order

import "github.com/valtzyy/CosmoHacks-canteen/backend/internal/db"

// Actor is who asks for a status change. The same transition can be allowed
// for one actor and not the other (a student may cancel only while PLACED).
type Actor int

const (
	ActorStudent Actor = iota
	ActorVendor
	ActorSystem
)

// transitions lists every legal move. Anything not listed is rejected.
var transitions = map[Actor]map[db.OrderStatus][]db.OrderStatus{
	ActorStudent: {
		db.OrderStatusPLACED: {db.OrderStatusCANCELLED},
	},
	ActorVendor: {
		db.OrderStatusPLACED:    {db.OrderStatusPREPARING, db.OrderStatusREADY, db.OrderStatusCANCELLED},
		db.OrderStatusPREPARING: {db.OrderStatusREADY, db.OrderStatusCANCELLED},
		db.OrderStatusREADY:     {db.OrderStatusPICKEDUP},
	},
	ActorSystem: {
		db.OrderStatusPLACED: {db.OrderStatusCANCELLED},
		db.OrderStatusREADY:  {db.OrderStatusEXPIRED},
	},
}

// CanTransition reports whether actor may move an order from one status to another.
func CanTransition(actor Actor, from, to db.OrderStatus) bool {
	for _, s := range transitions[actor][from] {
		if s == to {
			return true
		}
	}
	return false
}

// releasesCapacity reports whether moving to this status gives the slot seat
// and the pre-order stock back. Cancelled food was never cooked; expired food
// was, so it does not go back into stock.
func releasesCapacity(to db.OrderStatus) bool {
	return to == db.OrderStatusCANCELLED
}
