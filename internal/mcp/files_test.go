package mcp_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"imece/internal/gitx"
	"imece/internal/testnet"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCodeTaskThroughTheTools(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	nw := testnet.New(t)
	owner := start(t, nw.Founder)
	w := nw.Join("worker", nw.Founder)
	worker := start(t, w)

	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	put(t, filepath.Join(repo, "a.txt"), "one\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "first")
	notes := put(t, filepath.Join(t.TempDir(), "n.md"), "notes")

	text := owner.tool("imece_post", map[string]any{"title": "edit a", "body": "add a line",
		"repo":  map[string]any{"dir": repo, "scope": "snapshot"},
		"files": []map[string]any{{"path": notes, "name": "notes/n.md"}}})
	id := idPattern.FindStringSubmatch(text)[1]
	if !strings.Contains(text, "2 input file(s)") {
		t.Fatalf("post: %s", text)
	}

	next := worker.tool("imece_next", map[string]any{"wait_seconds": 5})
	m := regexp.MustCompile(`checked out at (\S+), base commit ([0-9a-f]{40})`).FindStringSubmatch(next)
	if m == nil || !strings.Contains(next, "notes") {
		t.Fatalf("imece_next did not tell where the repository is:\n%s", next)
	}
	work, base := m[1], m[2]
	if got, _ := os.ReadFile(filepath.Join(filepath.Dir(work), "inputs", "notes", "n.md")); string(got) != "notes" {
		t.Fatalf("input not downloaded: %q", got)
	}
	// A worker without a shell: it writes files and commits with imece_commit.
	held := map[string]any{"owner_key": string(nw.Founder.Key()), "task_id": id, "message": "second"}
	if text, isErr := worker.toolRaw("imece_commit", held); !isErr || !strings.Contains(text, "nothing to commit") {
		t.Fatalf("a commit with no change: %q %v", text, isErr)
	}
	put(t, filepath.Join(work, "a.txt"), "one\ntwo\n")
	if got := worker.tool("imece_commit", held); !strings.Contains(got, "1 file(s): a.txt") {
		t.Fatalf("commit: %s", got)
	}
	if msg := gitRun(t, work, "log", "-1", "--format=%an|%s"); msg != "imece worker|second" {
		t.Fatalf("the commit: %q", msg)
	}
	report := put(t, filepath.Join(t.TempDir(), "report.md"), "report")
	worker.tool("imece_submit", map[string]any{"owner_key": string(nw.Founder.Key()), "task_id": id, "summary": "done",
		"repo": map[string]any{"dir": work, "base": base}, "files": []map[string]any{{"path": report}}})

	res := owner.tool("imece_results", nil)
	if !strings.Contains(res, "result.bundle") || !strings.Contains(res, "report.md") {
		t.Fatalf("results: %s", res)
	}
	got := owner.tool("imece_fetch", map[string]any{"id": id, "repo": repo})
	if !strings.Contains(got, "refs/heads/imece/"+id) {
		t.Fatalf("fetch: %s", got)
	}
	if file := gitRun(t, repo, "show", "refs/heads/imece/"+id+":a.txt"); file != "one\ntwo" {
		t.Fatalf("fetched a.txt: %q", file)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if got := owner.tool("imece_outputs", map[string]any{"id": id, "dir": dir}); !strings.Contains(got, "report.md") {
		t.Fatalf("outputs: %s", got)
	}
	owner.tool("imece_accept", map[string]any{"id": id})
	if text, isErr := worker.toolRaw("imece_commit", held); !isErr || !strings.Contains(text, "no such running job") {
		t.Fatalf("a commit after the job ended: %q %v", text, isErr)
	}
}

func TestCommitNeedsARepository(t *testing.T) {
	nw := testnet.New(t)
	owner := start(t, nw.Founder)
	worker := start(t, nw.Join("worker", nw.Founder))
	id := idPattern.FindStringSubmatch(owner.tool("imece_post", map[string]any{"title": "no code"}))[1]
	worker.tool("imece_next", map[string]any{"wait_seconds": 5})
	text, isErr := worker.toolRaw("imece_commit", map[string]any{"owner_key": string(nw.Founder.Key()), "task_id": id, "message": "x"})
	if !isErr || !strings.Contains(text, "no repository clone") {
		t.Fatalf("commit without a repository: %q %v", text, isErr)
	}
}

// A task with no inputs still gets a work directory, so that the agent does
// not write its files where its session runs.
func TestNextGivesAWorkDirectory(t *testing.T) {
	nw := testnet.New(t)
	owner := start(t, nw.Founder)
	worker := start(t, nw.Join("worker", nw.Founder))
	owner.tool("imece_post", map[string]any{"title": "no inputs"})
	got := worker.tool("imece_next", map[string]any{"wait_seconds": 5})
	if !strings.Contains(got, "Work directory: ") || strings.Contains(got, "Input files are in") {
		t.Fatalf("next: %s", got)
	}
}

func TestNextCanSkipTheDownload(t *testing.T) {
	nw := testnet.New(t)
	owner := start(t, nw.Founder)
	worker := start(t, nw.Join("worker", nw.Founder))
	f := put(t, filepath.Join(t.TempDir(), "in.txt"), "x")
	owner.tool("imece_post", map[string]any{"title": "t", "files": []map[string]any{{"path": f}}})
	got := worker.tool("imece_next", map[string]any{"wait_seconds": 5, "fetch_inputs": false})
	if strings.Contains(got, "Input files are in") || !strings.Contains(got, "Input file: in.txt") {
		t.Fatalf("next: %s", got)
	}
}

// A code task whose repository is on a server: the worker's node clones it
// from there, the commits come back as usual.
func TestRemoteCodeTask(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	old := gitx.RemoteProtocols
	gitx.RemoteProtocols = append([]string{"file"}, old...)
	t.Cleanup(func() { gitx.RemoteProtocols = old })

	nw := testnet.New(t)
	owner := start(t, nw.Founder)
	w := nw.Join("worker", nw.Founder)
	worker := start(t, w)

	// "The server": a bare repository, and the owner's clone of it.
	server := filepath.Join(t.TempDir(), "server.git")
	gitRun(t, t.TempDir(), "init", "-q", "--bare", server)
	url := "file://" + filepath.ToSlash(server)
	mine := filepath.Join(t.TempDir(), "mine")
	gitRun(t, t.TempDir(), "-c", "protocol.file.allow=always", "clone", "-q", url, mine)
	put(t, filepath.Join(mine, "a.txt"), "one\n")
	gitRun(t, mine, "add", ".")
	gitRun(t, mine, "commit", "-q", "-m", "first")
	gitRun(t, mine, "-c", "protocol.file.allow=always", "push", "-q", "origin", "HEAD")
	base := gitRun(t, mine, "rev-parse", "HEAD")

	// An unpushed commit cannot be cloned by the worker; a password must not go into a card.
	put(t, filepath.Join(mine, "local.txt"), "x")
	gitRun(t, mine, "add", ".")
	gitRun(t, mine, "commit", "-q", "-m", "local")
	if text, isErr := owner.toolRaw("imece_post", map[string]any{"title": "t", "repo": map[string]any{"dir": mine, "remote": true}}); !isErr || !strings.Contains(text, "push it first") {
		t.Fatalf("an unpushed base: %q %v", text, isErr)
	}
	if text, isErr := owner.toolRaw("imece_post", map[string]any{"title": "t", "repo": map[string]any{"url": "https://me:hunter2@example.com/r.git"}}); !isErr || !strings.Contains(text, "password") {
		t.Fatalf("a URL with a password: %q %v", text, isErr)
	}

	text := owner.tool("imece_post", map[string]any{"title": "edit a", "body": "Add a line to a.txt.",
		"repo": map[string]any{"dir": mine, "remote": true, "base": base, "branch": "imece/edit-a"}})
	id := idPattern.FindStringSubmatch(text)[1]
	if strings.Contains(text, "1 input") {
		t.Fatalf("a remote repository travelled as an input: %s", text)
	}

	next := worker.tool("imece_next", map[string]any{"wait_seconds": 5})
	m := regexp.MustCompile(`checked out at (\S+), base commit ([0-9a-f]{40})`).FindStringSubmatch(next)
	if m == nil || m[2] != base || !strings.Contains(next, "imece-remote: "+url) {
		t.Fatalf("imece_next:\n%s", next)
	}
	work := m[1]
	if n := gitRun(t, work, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("a snapshot clone should be shallow: %s commits", n)
	}
	if !strings.Contains(next, "branch for the work: imece/edit-a") || !strings.Contains(next, "Remote (origin of the clone): "+url) {
		t.Fatalf("imece_next does not name the push branch:\n%s", next)
	}
	put(t, filepath.Join(work, "a.txt"), "one\ntwo\n")
	held := map[string]any{"owner_key": string(nw.Founder.Key()), "task_id": id}
	worker.tool("imece_commit", map[string]any{"owner_key": held["owner_key"], "task_id": id, "message": "second"})
	gitRun(t, work, "push", "-q")
	if got := gitRun(t, server, "rev-parse", "imece/edit-a"); got != gitRun(t, work, "rev-parse", "HEAD") {
		t.Fatalf("the worker's push is not on the server: %s", got)
	}
	worker.tool("imece_submit", map[string]any{"owner_key": held["owner_key"], "task_id": id, "summary": "done",
		"repo": map[string]any{"dir": work}})

	// A fresh repository of the owner's lacks the base: it comes from the server.
	fresh := t.TempDir()
	gitRun(t, fresh, "init", "-q")
	if got := owner.tool("imece_fetch", map[string]any{"id": id, "repo": fresh}); !strings.Contains(got, "refs/heads/imece/"+id) {
		t.Fatalf("fetch: %s", got)
	}
	if file := gitRun(t, fresh, "show", "imece/"+id+":a.txt"); file != "one\ntwo" {
		t.Fatalf("a.txt: %q", file)
	}
	if parent := gitRun(t, fresh, "rev-parse", "imece/"+id+"~1"); parent != base {
		t.Fatalf("the result does not sit on the base: %s", parent)
	}
	owner.tool("imece_accept", map[string]any{"id": id})
}
