//go:build windows

package main

import (
	"os"
	"syscall"
)

// watchParent returns a function that tells whether the process that started
// this one has ended. On Windows a process keeps its parent's ID after the
// parent ends (os.Getppid never changes), so the parent is held by a handle,
// which also keeps its ID from going to a new process, and asked whether it
// has ended.
func watchParent() func() bool { return watchProcess(os.Getppid()) }

// errNoProcess is ERROR_INVALID_PARAMETER, OpenProcess's answer for an ID that
// no process has.
const errNoProcess = syscall.Errno(87)

func watchProcess(pid int) func() bool {
	if pid <= 0 { // the parent's ID is not known: nothing to watch
		return func() bool { return false }
	}
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// No process has the ID: the parent ended before this one asked.
		// Another error (access denied) leaves no way to tell; the wait then
		// ends at its timeout, as before.
		gone := err == errNoProcess
		return func() bool { return gone }
	}
	return func() bool {
		ev, err := syscall.WaitForSingleObject(h, 0)
		return err == nil && ev == syscall.WAIT_OBJECT_0
	}
}
