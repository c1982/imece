package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// localRemotes lets tests use file:// remotes; production allows only https and ssh.
func localRemotes(t *testing.T) {
	t.Helper()
	old := RemoteProtocols
	RemoteProtocols = append([]string{"file"}, old...)
	t.Cleanup(func() { RemoteProtocols = old })
}

func TestCheckRemote(t *testing.T) {
	for _, ok := range []string{"https://github.com/a/b.git", "ssh://git@github.com/a/b.git", "git@github.com:a/b.git",
		"github.com:a/b", "https://user@host.example/x"} {
		if err := CheckRemote(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-u=x", "file:///etc", "/home/me/repo", "../repo", "ext::sh -c id", "http://h/x",
		"https://u:secret@h/x", "git://h/x", "C:/repo", "https://h/x y", "fd::5"} {
		if err := CheckRemote(bad); err == nil {
			t.Errorf("%q was allowed", bad)
		}
	}
}

func TestCloneRemoteAndBringTheResultBack(t *testing.T) {
	need(t)
	localRemotes(t)
	ctx := context.Background()
	src := newRepo(t)
	g(t, src, "tag", "-a", "-m", "v1", "v1", "HEAD~1")
	url := "file://" + filepath.ToSlash(src)
	head := g(t, src, "rev-parse", "HEAD")
	if got, err := ResolveRemote(ctx, url, ""); err != nil || got != head {
		t.Fatalf("resolve HEAD: %s %v", got, err)
	}
	first := g(t, src, "rev-parse", "HEAD~1")
	if got, err := ResolveRemote(ctx, url, "v1"); err != nil || got != first {
		t.Fatalf("resolve an annotated tag: %s %v, want %s", got, err, first)
	}
	if _, err := ResolveRemote(ctx, url, "nope"); err == nil {
		t.Fatal("a missing ref resolved")
	}

	// The worker: a shallow clone of the base, a commit, a bundle of base..HEAD.
	work := filepath.Join(t.TempDir(), "repo")
	if err := CloneRemote(ctx, url, first, true, work); err != nil {
		t.Fatal(err)
	}
	if n := g(t, work, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("a shallow clone has %s commits", n)
	}
	if err := CloneRemote(ctx, url, head, true, work); err == nil {
		t.Fatal("a clone over an existing directory")
	}
	write(t, work, "w.txt", "worker\n")
	if _, err := Commit(work, "work"); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "result.bundle")
	if err := Result(work, first, out); err != nil {
		t.Fatal(err)
	}

	// The owner, in a clone that lacks the base: it is fetched from the remote.
	owner := t.TempDir()
	g(t, owner, "init", "--quiet")
	if err := FetchRemoteCommit(ctx, owner, url, first, "t1"); err != nil {
		t.Fatal(err)
	}
	got, err := Fetch(owner, "", out, "t1")
	if err != nil || got.Replayed {
		t.Fatalf("fetch: %+v %v", got, err)
	}
	if file := g(t, owner, "show", "imece/t1:w.txt"); file != "worker" {
		t.Fatalf("w.txt: %q", file)
	}
	if parent := g(t, owner, "rev-parse", "imece/t1~1"); parent != first {
		t.Fatalf("the result does not sit on the base: %s", parent)
	}

	// A cancelled clone leaves nothing behind.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	gone := filepath.Join(t.TempDir(), "repo")
	if err := CloneRemote(cctx, url, head, false, gone); err == nil {
		t.Fatal("a cancelled clone succeeded")
	}
	if _, err := os.Stat(gone); err == nil {
		t.Fatal("a cancelled clone left its directory")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(gone), ".clone-*")); len(left) != 0 {
		t.Fatalf("temporary clones left: %v", left)
	}
}

func TestOnRemoteAndRemoteURL(t *testing.T) {
	need(t)
	localRemotes(t)
	src := newRepo(t)
	clone := filepath.Join(t.TempDir(), "c")
	if _, err := (cmd{}).git("-c", "protocol.file.allow=always", "clone", "--quiet", "file://"+filepath.ToSlash(src), clone); err != nil {
		t.Fatal(err)
	}
	if u, err := RemoteURL(clone); err != nil || !strings.HasPrefix(u, "file://") {
		t.Fatalf("remote url: %s %v", u, err)
	}
	head := g(t, clone, "rev-parse", "HEAD")
	if !OnRemote(clone, head) {
		t.Fatal("a pushed commit is not on the remote")
	}
	write(t, clone, "local.txt", "x")
	g(t, clone, "add", ".")
	g(t, clone, "commit", "--quiet", "-m", "local only")
	if OnRemote(clone, g(t, clone, "rev-parse", "HEAD")) {
		t.Fatal("an unpushed commit is on the remote")
	}
	if _, err := RemoteURL(newRepo(t)); err == nil {
		t.Fatal("a repository without a remote has a URL")
	}
}
