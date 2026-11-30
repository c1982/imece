//go:build !windows

package main

import "os"

// watchParent returns a function that tells whether the process that started
// this one has ended. On Unix an orphan gets a new parent (init or a
// subreaper), so a changed parent ID means the first one has ended.
func watchParent() func() bool {
	parent := os.Getppid()
	return func() bool { return os.Getppid() != parent }
}
