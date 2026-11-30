// Package localapi is the node's local HTTP API: the one way the CLI, the MCP
// shim and the web page (imece app) act on a running node. It listens on the
// loopback interface only and every request carries a token that the node
// wrote to local.json at start. The same handler, without the token check,
// is also given to the launcher (API), which serves it to its page under its
// own token.
package localapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"imece/internal/node"
)

// Constants of the local API.
const (
	DefaultPort    = 7811
	FileName       = "local.json"
	MaxWaitSeconds = 50
	Prefix         = "/local/v1"
	maxBody        = 4 << 20
)

// Info is the content of local.json: where the API listens and the token.
type Info struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

// Server is the local API of one node.
type Server struct {
	node  *node.Node
	info  Info
	path  string
	ln    net.Listener
	hosts map[string]bool

	quit     chan struct{} // closed when the server shuts down; ends open streams
	quitOnce sync.Once

	clonesMu sync.Mutex
	clones   map[string]*cloneJob // remote clones in progress, by destination
}

// Listen binds 127.0.0.1:port (0 picks a free port), makes a fresh token and
// writes local.json into dir, replacing any older one.
func Listen(n *node.Node, dir string, port int) (*Server, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		ln.Close()
		return nil, err
	}
	addr := ln.Addr().String()
	_, p, _ := net.SplitHostPort(addr)
	s := &Server{
		node: n, ln: ln, path: filepath.Join(dir, FileName),
		info:  Info{Addr: addr, Token: hex.EncodeToString(raw[:])},
		hosts: map[string]bool{addr: true, "localhost:" + p: true},
		quit:  make(chan struct{}),
	}
	if err := writeInfo(s.path, s.info); err != nil {
		ln.Close()
		return nil, err
	}
	return s, nil
}

func writeInfo(path string, info Info) error {
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

const csp = "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// SetHeaders sets the security headers every answer of a local web server has
// (this one and the launcher).
func SetHeaders(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", csp)
}

// API is the handler of everything under Prefix, with no token check: the
// caller must check one. The launcher mounts it in its own server, in the
// process that runs the node.
func (s *Server) API() http.Handler { return s.api() }

// Addr is the address the API listens on.
func (s *Server) Addr() string { return s.info.Addr }

// Serve answers requests until ctx ends, then removes local.json if it is
// still this server's.
func (s *Server) Serve(ctx context.Context) error {
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	srv.RegisterOnShutdown(func() { s.quitOnce.Do(func() { close(s.quit) }) })
	go func() {
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
	}()
	err := srv.Serve(s.ln)
	s.removeInfo()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) removeInfo() {
	if cur, err := ReadInfo(s.path); err == nil && cur.Token == s.info.Token {
		_ = os.Remove(s.path)
	}
}

// ReadInfo reads a local.json.
func ReadInfo(path string) (Info, error) {
	var info Info
	raw, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return info, fmt.Errorf("localapi: %s: %w", path, err)
	}
	return info, nil
}

// liveClient asks a node whether it runs. It does not follow redirects: a
// node never sends one.
var liveClient = &http.Client{
	Timeout:       2 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Live tells whether a node runs at the local.json in path. A node that stops
// in the normal way removes its local.json, but a node that crashes or is
// killed (Task Manager, kill -9, a power cut) leaves it.
//
// Only clear signs make a node dead: no local.json, an address that is not
// loopback (the node binds only 127.0.0.1), nothing that accepts the
// connection, or a program that answers but is not this node (a redirect or a
// 4xx, as a wrong token gives). A node that accepts the connection but is slow
// to answer, or answers 5xx, is live: the secret must not change and the
// folder must not be deleted under a busy node.
func Live(path string) bool {
	info, err := ReadInfo(path)
	if err != nil || info.Addr == "" || info.Token == "" {
		return false
	}
	host, _, err := net.SplitHostPort(info.Addr)
	if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		return false
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+info.Addr+Prefix+"/status", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	resp, err := liveClient.Do(req)
	if err != nil {
		var dial *net.OpError
		if errors.As(err, &dial) && dial.Op == "dial" {
			return false // nothing listens there
		}
		var ne net.Error
		return errors.As(err, &ne) && ne.Timeout() // connected, but slow: a busy node
	}
	resp.Body.Close()
	return resp.StatusCode < 300 || resp.StatusCode >= 500
}

// hostGuard refuses a request whose Host is not this server's address (a page
// that rebinds its DNS name to 127.0.0.1) and sets the security headers on
// every answer.
func (s *Server) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SetHeaders(w.Header())
		if !s.hosts[strings.ToLower(r.Host)] {
			writeError(w, http.StatusForbidden, "unexpected Host header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tokenGuard refuses a request without the token.
func (s *Server) tokenGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(s.info.Token)) != 1 {
			writeError(w, http.StatusUnauthorized, "missing or wrong token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
