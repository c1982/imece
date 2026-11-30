//go:build !windows

package main

import (
	"io"
	"os"
)

// startParent is the parent's ID when this process started. It is read before
// the wait starts to watch, so a parent that ends in between is seen too: by
// then the orphan already has a new parent.
var startParent = os.Getppid()

// watchParent returns a function that tells whether the process that started
// this one has ended, and a function that ends the watch. On Unix an orphan
// gets a new parent (init or a subreaper), so a changed parent ID means the
// first one has ended.
func watchParent(io.Writer) (gone func() bool, stop func()) {
	return func() bool { return os.Getppid() != startParent }, func() {}
}
