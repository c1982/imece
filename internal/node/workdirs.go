package node

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Work folders: a job's inputs and its clone of the repository live in
// WorkDir until nothing can use them again. A clone can be large (a Unity
// project's Library folder alone is gigabytes), so the node removes them.
const (
	// WorkKeep is how long the folder of a job that could come back to this
	// node (rejected, released, blocked) is kept after the job last changed.
	// Taken again, the job goes on in the same clone.
	WorkKeep = 7 * 24 * time.Hour
	// workSweepEvery is how often the node looks for folders to remove.
	workSweepEvery = 10 * time.Minute
	// trashPrefix marks a folder taken out of use and not yet removed.
	trashPrefix = ".trash-"
)

// workKept says if the folder of a job with this status is still of use at
// age (the time since the job last changed).
func workKept(status string, age time.Duration) bool {
	switch status {
	case JobRunning, JobOutbox, JobDelivered:
		// Running, or waiting on the owner, who can reject the result: the
		// next attempt goes on in the same clone.
		return true
	case JobRejected, JobReleased, JobBlocked:
		return age < WorkKeep
	}
	// accepted, stale, lost, failed: no attempt of this node comes back
	// to the folder (a task given to this node again gets a new clone).
	return false
}

// SweepWork removes the work folders no job can use again: those of finished
// jobs, those of jobs that ended more than WorkKeep ago and those of no job.
// It returns how many it removed.
func (n *Node) SweepWork() (int, error) {
	root := filepath.Join(n.dir, "work")
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	retired, err := n.retireWork(root, entries)
	errs := []error{err}
	removed := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), trashPrefix) {
			// Left by a sweep that could not finish.
			errs = append(errs, os.RemoveAll(filepath.Join(root, e.Name())))
		}
	}
	for _, name := range retired {
		// A file still open (Windows) stops it; the next sweep tries again.
		rerr := os.RemoveAll(filepath.Join(root, name))
		if rerr == nil {
			removed++
		}
		errs = append(errs, rerr)
	}
	return removed, errors.Join(errs...)
}

// retireWork renames the folders to remove out of the way, under workMu so
// that a job taken meanwhile cannot start in one of them, and returns their
// new names.
func (n *Node) retireWork(root string, entries []os.DirEntry) ([]string, error) {
	n.workMu.Lock()
	defer n.workMu.Unlock()
	js, err := n.Jobs()
	if err != nil {
		return nil, err
	}
	now := n.now()
	kept := map[string]bool{}
	for _, j := range js {
		if workKept(j.Status, now.Sub(time.Unix(j.UpdatedAt, 0))) {
			kept[filepath.Base(n.WorkDir(j.Owner, j.Grant.Task.ID))] = true
		}
	}
	var retired []string
	var errs []error
	stamp := strconv.FormatInt(now.UnixNano(), 36)
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, trashPrefix) || kept[name] {
			continue
		}
		to := trashPrefix + stamp + "-" + name
		if err := os.Rename(filepath.Join(root, name), filepath.Join(root, to)); err != nil {
			if !errors.Is(err, fs.ErrNotExist) { // another sweep took it
				errs = append(errs, err)
			}
			continue
		}
		retired = append(retired, to)
	}
	return retired, errors.Join(errs...)
}

// sweepWork is SweepWork for the background: it logs what it did.
func (n *Node) sweepWork() {
	removed, err := n.SweepWork()
	if removed > 0 {
		n.logf("removed %d work folder(s) no job uses", removed)
	}
	if err != nil {
		n.logf("work folders: %v", err)
	}
}
