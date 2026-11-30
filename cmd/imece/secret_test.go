package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"imece/internal/localapi"
)

// `imece secret --new` refuses under a running node, but not over the
// local.json of a node that crashed: nothing answers there.
func TestSecretChangesOnlyWhenNoNodeRuns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "n")
	if code, _, msg := exec(t, "init", "--dir", dir, "--name", "solo"); code != 0 {
		t.Fatalf("init: %d %s", code, msg)
	}
	local := filepath.Join(dir, localapi.FileName)

	if err := os.WriteFile(local, []byte(`{"addr":"127.0.0.1:1","token":"t"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, msg := exec(t, "secret", "--dir", dir, "--new"); code != 0 {
		t.Fatalf("new secret over a dead node's local.json: %d %s", code, msg)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("{}")) }))
	defer srv.Close()
	raw := `{"addr":"` + strings.TrimPrefix(srv.URL, "http://") + `","token":"t"}`
	if err := os.WriteFile(local, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, msg := exec(t, "secret", "--dir", dir, "--new"); code == 0 || !strings.Contains(msg, "stop the node") {
		t.Fatalf("new secret under a running node: %d %s", code, msg)
	}
}
