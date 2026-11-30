package launcher

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"imece/internal/localapi"
)

// writeLocal writes a local.json at which nothing answers, as a node that
// died leaves it.
func writeLocal(path string) error {
	raw, _ := json.Marshal(localapi.Info{Addr: "127.0.0.1:1", Token: "t"})
	return os.WriteFile(path, raw, 0o600)
}

// writeLiveLocal writes a local.json whose node answers, as a node that
// another process runs (imece node).
func writeLiveLocal(t *testing.T, path string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != localapi.Prefix+"/status" || r.Header.Get("Authorization") != "Bearer live" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	raw, _ := json.Marshal(localapi.Info{Addr: strings.TrimPrefix(srv.URL, "http://"), Token: "live"})
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func removeLocal(path string) error { return os.Remove(path) }
