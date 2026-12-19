// Package realtime is a tiny in-process publish/subscribe hub used to push
// order updates to browsers over Server-Sent Events.
//
// It is deliberately simple: one API process, no external broker. To run
// several API replicas you would swap it for Postgres LISTEN/NOTIFY or Redis.
package realtime

import "sync"

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan Event]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[string]map[chan Event]struct{}{}} }

// Subscribe returns a channel of events for a topic and a function to stop.
func (h *Hub) Subscribe(topic string) (<-chan Event, func()) {
	ch := make(chan Event, 16)
	h.mu.Lock()
	if h.subs[topic] == nil {
		h.subs[topic] = map[chan Event]struct{}{}
	}
	h.subs[topic][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[topic][ch]; ok {
			delete(h.subs[topic], ch)
			close(ch)
			if len(h.subs[topic]) == 0 {
				delete(h.subs, topic)
			}
		}
		h.mu.Unlock()
	}
}

// Publish never blocks: a slow subscriber simply misses an event and will
// catch up on its next fetch.
func (h *Hub) Publish(topic string, ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[topic] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func OrderTopic(id string) string  { return "order:" + id }
func VendorTopic(id string) string { return "vendor:" + id }
