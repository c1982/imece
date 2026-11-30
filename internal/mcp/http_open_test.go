package mcp

import (
	"testing"
	"time"
)

// A new session pushes out the oldest one when the table is full, also when
// every session was used after the new one read the clock (a lookup or an
// open that ran while it waited for the lock).
func TestOpenPushesOutTheOldestEvenWhenAllAreNewer(t *testing.T) {
	h := NewHTTP(func() *Server { return &Server{} })
	later := time.Now().Add(time.Minute)
	for i := 0; i < maxSessions; i++ {
		h.sessions[string(rune('a'+i))] = &httpSession{used: later.Add(time.Duration(i) * time.Second)}
	}
	done := make(chan string, 1)
	go func() {
		_, id := h.open()
		done <- id
	}()
	select {
	case id := <-done:
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.sessions) != maxSessions || h.sessions[id] == nil {
			t.Fatalf("%d sessions, new one kept: %v", len(h.sessions), h.sessions[id] != nil)
		}
		if h.sessions["a"] != nil {
			t.Fatal("the oldest session was not the one pushed out")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("open did not return: it loops with the lock held")
	}
}
