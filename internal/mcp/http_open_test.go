package mcp

import (
	"strconv"
	"testing"
	"time"
)

// When the table is full and every session was used at the same time as the
// clock shows now (a coarse clock), a new session pushes out one of them and
// open returns.
func TestOpenPushesOutOneWhenAllWereUsedNow(t *testing.T) {
	h := NewHTTP(func() *Server { return &Server{} })
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return at }
	for i := 0; i < maxSessions; i++ {
		h.sessions[strconv.Itoa(i)] = &httpSession{used: at}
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
	case <-time.After(5 * time.Second):
		t.Fatal("open did not return: it loops with the lock held")
	}
}

// A new session pushes out the oldest one and gets the time of the clock.
func TestOpenPushesOutTheOldest(t *testing.T) {
	h := NewHTTP(func() *Server { return &Server{} })
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return at }
	for i := 0; i < maxSessions; i++ {
		h.sessions[strconv.Itoa(i)] = &httpSession{used: at.Add(time.Duration(i-maxSessions) * time.Second)}
	}
	_, id := h.open()
	if h.sessions["0"] != nil {
		t.Fatal("the oldest session was not the one pushed out")
	}
	if h.sessions[id] == nil || !h.sessions[id].used.Equal(at) {
		t.Fatalf("new session %v", h.sessions[id])
	}
}
