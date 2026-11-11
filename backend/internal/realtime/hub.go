// Package realtime pushes live events (new KOT, ticket ready, bill requested ...) to the
// POS screens using Server-Sent Events: one-way, works through proxies, reconnects by itself.
package realtime

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

type client struct {
	role string
	ch   chan []byte
}

type ticket struct {
	userID, outletID, role string
	exp                    time.Time
}

type Hub struct {
	mu      sync.RWMutex
	outlets map[string]map[*client]struct{}
	tickets map[string]ticket
}

func NewHub() *Hub {
	return &Hub{outlets: map[string]map[*client]struct{}{}, tickets: map[string]ticket{}}
}

// Publish sends to everyone connected to the outlet whose role is in audience (empty audience = all roles).
func (h *Hub) Publish(outletID string, audience []string, ev Event) {
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.outlets[outletID] {
		if len(audience) > 0 && !contains(audience, c.role) {
			continue
		}
		select {
		case c.ch <- payload:
		default: // slow client: drop the event, it will resync on its next refresh
		}
	}
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// NewTicket makes a 60-second, single-use ticket (EventSource cannot send an Authorization header).
func (h *Hub) NewTicket(userID, outletID, role string) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	t := base64.RawURLEncoding.EncodeToString(b)
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for k, v := range h.tickets { // drop expired tickets
		if now.After(v.exp) {
			delete(h.tickets, k)
		}
	}
	h.tickets[t] = ticket{userID: userID, outletID: outletID, role: role, exp: now.Add(60 * time.Second)}
	return t
}

func (h *Hub) consume(t string) (ticket, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tk, ok := h.tickets[t]
	delete(h.tickets, t)
	return tk, ok && time.Now().Before(tk.exp)
}

// Stream is GET /api/stream?ticket=...  (must NOT sit behind a request timeout).
func (h *Hub) Stream(w http.ResponseWriter, r *http.Request) {
	tk, ok := h.consume(r.URL.Query().Get("ticket"))
	if !ok {
		http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	c := &client{role: tk.role, ch: make(chan []byte, 64)}
	h.mu.Lock()
	if h.outlets[tk.outletID] == nil {
		h.outlets[tk.outletID] = map[*client]struct{}{}
	}
	h.outlets[tk.outletID][c] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.outlets[tk.outletID], c)
		h.mu.Unlock()
	}()

	fmt.Fprint(w, "retry: 3000\n\n: connected\n\n")
	fl.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-c.ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}
