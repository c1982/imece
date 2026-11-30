package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

// Limits of the HTTP endpoint.
const (
	// SessionHeader carries the session a client was given at initialize.
	SessionHeader = "Mcp-Session-Id"
	maxHTTPBody   = 4 << 20
	sessionIdle   = 24 * time.Hour
	maxSessions   = 64
)

// HTTP serves MCP over HTTP: a client POSTs one JSON-RPC message and gets the
// answer as one JSON body (the Streamable HTTP transport, with no stream: a
// GET is answered 405). The caller authenticates the request; this handler
// checks nothing.
//
// Each client that initializes gets its own Server, and with it its own
// record of what imece_results has shown it. A client that sends no session
// (the stateless era) shares one Server.
type HTTP struct {
	newServer func() *Server
	now       func() time.Time // the clock; a test sets it

	mu       sync.Mutex
	sessions map[string]*httpSession
	shared   *Server
}

type httpSession struct {
	srv  *Server
	used time.Time
}

// NewHTTP makes the handler; newServer makes the Server of a session.
func NewHTTP(newServer func() *Server) *HTTP {
	return &HTTP{newServer: newServer, now: time.Now, sessions: map[string]*httpSession{}}
}

func (h *HTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
	case http.MethodDelete: // the client ends its session
		h.mu.Lock()
		delete(h.sessions, r.Header.Get(SessionHeader))
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "this endpoint answers POST only", http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHTTPBody))
	if err != nil {
		writeRPC(w, http.StatusRequestEntityTooLarge, response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeInvalidRequest, "request too large", nil}})
		return
	}
	var m message
	if err := json.Unmarshal(raw, &m); err != nil {
		writeRPC(w, http.StatusBadRequest, response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeParse, "parse error", nil}})
		return
	}
	if m.JSONRPC != "2.0" || (m.Method == "" && len(m.ID) == 0) {
		writeRPC(w, http.StatusBadRequest, response{JSONRPC: "2.0", ID: nullID(m.ID), Error: &rpcError{codeInvalidRequest, "invalid request", nil}})
		return
	}
	sid := r.Header.Get(SessionHeader)
	if m.Method == "" { // a response to a request of ours: the server sends none
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if len(m.ID) == 0 { // a notification
		if srv := h.lookup(sid); srv != nil {
			srv.notification(m)
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var srv *Server
	switch {
	case m.Method == "initialize":
		srv, sid = h.open()
		w.Header().Set(SessionHeader, sid)
	case sid != "":
		if srv = h.lookup(sid); srv == nil {
			writeRPC(w, http.StatusNotFound, response{JSONRPC: "2.0", ID: m.ID, Error: &rpcError{codeInvalidRequest, "unknown session; send initialize again", nil}})
			return
		}
	default:
		srv = h.sharedServer()
	}
	resp, ok := srv.run(r.Context(), m)
	if !ok { // the client cancelled it
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeRPC(w, http.StatusOK, resp)
}

func writeRPC(w http.ResponseWriter, status int, resp response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

// open starts a session.
func (h *HTTP) open() (*Server, string) {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	srv := h.newServer()
	h.mu.Lock()
	defer h.mu.Unlock()
	// Read the clock under the lock: a lookup that ran while this open
	// waited would otherwise be newer than the new session.
	now := h.now()
	for k, s := range h.sessions { // forget the idle ones
		if now.Sub(s.used) > sessionIdle {
			delete(h.sessions, k)
		}
	}
	// And then the oldest. The search starts from the first session, not
	// from now: on a coarse clock every session can have been used at now,
	// and a search for one before now would find none and loop for ever
	// with the lock held.
	for len(h.sessions) >= maxSessions {
		oldest, at := "", time.Time{}
		for k, s := range h.sessions {
			if oldest == "" || s.used.Before(at) {
				oldest, at = k, s.used
			}
		}
		delete(h.sessions, oldest)
	}
	h.sessions[id] = &httpSession{srv: srv, used: now}
	return srv, id
}

func (h *HTTP) lookup(id string) *Server {
	if id == "" {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	if s == nil {
		return nil
	}
	s.used = h.now()
	return s.srv
}

func (h *HTTP) sharedServer() *Server {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.shared == nil {
		h.shared = h.newServer()
	}
	return h.shared
}
