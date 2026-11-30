//go:build windows

package main

import (
	"os"
	osexec "os/exec"
	"testing"
)

// The watch sees a process end, although Windows never changes the parent ID
// that os.Getppid reports.
func TestWatchProcessSeesItEnd(t *testing.T) {
	if watchProcess(os.Getpid())() {
		t.Fatal("this process counts as ended")
	}
	cmd := osexec.Command("ping", "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	gone := watchProcess(cmd.Process.Pid)
	if gone() {
		t.Fatal("a running process counts as ended")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if !gone() {
		t.Fatal("an ended process does not count as ended")
	}
	if watchProcess(0)() || watchProcess(-1)() {
		t.Fatal("an unknown parent counts as ended")
	}
}
