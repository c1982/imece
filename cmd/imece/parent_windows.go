//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// watchParent returns a function that tells whether the process that started
// this one has ended, and a function that ends the watch. On Windows a process
// keeps its parent's ID after the parent ends (os.Getppid never changes), so
// the parent is held by a handle and asked whether it has ended. When the
// watch cannot be set up, a line goes to warn and the wait ends at its timeout.
func watchParent(warn io.Writer) (gone func() bool, stop func()) {
	self, err := creationTime(windows.CurrentProcess())
	if err == nil {
		gone, stop, err = watchProcess(os.Getppid(), self)
	}
	if err != nil {
		fmt.Fprintf(warn, "imece: cannot watch the process that started this wait (%v); the wait ends only at its timeout.\n", err)
		return never, func() {}
	}
	return gone, stop
}

// watchProcess watches the process with the ID pid. child is the creation
// time of a child of that process: a process with the ID that was created
// after its child is not the parent, but a new process that got the ID after
// the parent ended. The handle keeps the ID from going to a new process only
// from the time it is open.
func watchProcess(pid int, child windows.Filetime) (gone func() bool, stop func(), err error) {
	if pid <= 0 {
		return nil, nil, errors.New("the parent's process ID is not known")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		// No process has the ID: the parent ended before the watch started.
		return always, func() {}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	created, err := creationTime(h)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, nil, err
	}
	if created.Nanoseconds() > child.Nanoseconds() {
		_ = windows.CloseHandle(h)
		return always, func() {}, nil
	}
	return func() bool {
		ev, err := windows.WaitForSingleObject(h, 0)
		return err == nil && ev == windows.WAIT_OBJECT_0
	}, func() { _ = windows.CloseHandle(h) }, nil
}

func creationTime(h windows.Handle) (windows.Filetime, error) {
	var created, exited, kernel, user windows.Filetime
	err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user)
	return created, err
}

func never() bool  { return false }
func always() bool { return true }
