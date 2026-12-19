package realtime

import "testing"

func TestPublishSubscribe(t *testing.T) {
	h := NewHub()
	ch, stop := h.Subscribe("order:1")
	h.Publish("order:1", Event{Type: "status", Data: "READY"})
	h.Publish("order:2", Event{Type: "status", Data: "IGNORED"})
	if ev := <-ch; ev.Data != "READY" {
		t.Fatalf("got %v", ev)
	}
	stop()
	stop()                                      // safe to call twice
	h.Publish("order:1", Event{Type: "status"}) // must not panic after unsubscribe
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after stop")
	}
}
