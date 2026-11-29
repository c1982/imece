package mcp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"imece/internal/testnet"
)

func TestSubmitTakesFileContentAndNextGivesTheCalls(t *testing.T) {
	nw := testnet.New(t)
	owner := start(t, nw.Founder)
	worker := start(t, nw.Join("worker", nw.Founder))

	id := idPattern.FindStringSubmatch(owner.tool("imece_post", map[string]any{"title": "summarise", "body": "write summary.md"}))[1]
	next := worker.tool("imece_next", map[string]any{"wait_seconds": 5})
	ref := `{"owner_key":"` + string(nw.Founder.Key()) + `","task_id":"` + id + `"`
	for _, call := range []string{"imece_heartbeat ", "imece_submit ", "imece_block ", "imece_release "} {
		if !strings.Contains(next, call+ref) {
			t.Fatalf("imece_next should give %s with its arguments:\n%s", call, next)
		}
	}
	if strings.Contains(next, "imece_subtask "+ref) {
		t.Fatalf("a task without subtasks should not offer imece_subtask:\n%s", next)
	}

	held := map[string]any{"owner_key": string(nw.Founder.Key()), "task_id": id, "summary": "done"}
	held["files"] = []map[string]any{{"content": "x"}}
	if got, isErr := worker.toolRaw("imece_submit", held); !isErr || !strings.Contains(got, "name") {
		t.Fatalf("content without a name should fail: %s", got)
	}
	held["files"] = []map[string]any{{"path": "/x", "name": "a", "content": "x"}}
	if got, isErr := worker.toolRaw("imece_submit", held); !isErr {
		t.Fatalf("path and content together should fail: %s", got)
	}
	const text = "# Summary\n\n- one\n"
	held["files"] = []map[string]any{{"name": "summary.md", "content": text}}
	worker.tool("imece_submit", held)

	dir := t.TempDir()
	owner.tool("imece_outputs", map[string]any{"id": id, "dir": dir})
	if b, err := os.ReadFile(filepath.Join(dir, "summary.md")); err != nil || string(b) != text {
		t.Fatalf("output file: %q, %v", b, err)
	}
}
