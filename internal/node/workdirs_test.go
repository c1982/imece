package node

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"imece/internal/proto"
)

func TestTheWorkFoldersNoJobUsesAreRemoved(t *testing.T) {
	nw := newNetwork(t)
	owner := nw.join("owner")
	worker := nw.join("worker", owner)
	root := filepath.Join(worker.dir, "work")

	// mkWork puts a file in a work folder, as a clone would.
	mkWork := func(name string) string {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, "repo"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "repo", "big"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	exists := func(dir string) bool { _, err := os.Stat(dir); return err == nil }
	sweep := func() {
		t.Helper()
		if _, err := worker.SweepWork(); err != nil {
			t.Fatal(err)
		}
	}

	submitOne(t, owner, worker, "accepted")
	if _, err := owner.Accept("accepted"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the acceptance", func() bool { return jobStatus(t, worker, "accepted") == JobAccepted })
	// A rejected task goes back to the queue; the job is set by hand so that
	// the worker does not take it again here.
	submitOne(t, owner, worker, "rejected")
	js, _ := worker.jobs(`task_id=?`, "rejected")
	worker.setJob(js[0], JobRejected, "again", 0, 0)
	submitOne(t, owner, worker, "delivered")
	post(t, owner, proto.TaskSpec{ID: "running", Title: "running"})
	if j := next(t, worker); j == nil || j.Grant.Task.ID != "running" {
		t.Fatalf("job: %+v", j)
	}

	accepted := mkWork(filepath.Base(worker.WorkDir(owner.Key(), "accepted")))
	rejected := mkWork(filepath.Base(worker.WorkDir(owner.Key(), "rejected")))
	delivered := mkWork(filepath.Base(worker.WorkDir(owner.Key(), "delivered")))
	running := mkWork(filepath.Base(worker.WorkDir(owner.Key(), "running")))
	orphan := mkWork("0123456789abcdef-gone")
	leftover := mkWork(trashPrefix + "old")

	sweep()
	for dir, want := range map[string]bool{accepted: false, rejected: true, delivered: true, running: true, orphan: false, leftover: false} {
		if exists(dir) != want {
			t.Errorf("%s: kept %v, want %v", filepath.Base(dir), exists(dir), want)
		}
	}

	// A rejected job not taken again for WorkKeep: its folder goes too.
	nw.clock.add(WorkKeep + time.Hour)
	sweep()
	if exists(rejected) || !exists(delivered) || !exists(running) {
		t.Errorf("after %v: rejected %v, delivered %v, running %v", WorkKeep, exists(rejected), exists(delivered), exists(running))
	}
	if es, _ := os.ReadDir(root); len(es) != 2 {
		t.Errorf("work folder holds %d entries, want 2", len(es))
	}
}

func TestASweepWithNoWorkFolderDoesNothing(t *testing.T) {
	nw := newNetwork(t)
	if n, err := nw.founder.SweepWork(); n != 0 || err != nil {
		t.Fatalf("sweep: %d %v", n, err)
	}
}
