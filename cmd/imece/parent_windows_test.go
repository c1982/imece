//go:build windows

package main

import (
	"os"
	osexec "os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func now() windows.Filetime { return windows.NsecToFiletime(time.Now().UnixNano()) }

// The watch sees a process end, although Windows never changes the parent ID
// that os.Getppid reports.
func TestWatchProcessSeesItEnd(t *testing.T) {
	gone, stop, err := watchProcess(os.Getpid(), now())
	if err != nil {
		t.Fatal(err)
	}
	if gone() {
		t.Fatal("this process counts as ended")
	}
	stop()

	cmd := osexec.Command("ping", "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	gone, stop, err = watchProcess(cmd.Process.Pid, now())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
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
}

// A process created after the child cannot be its parent: Windows gave the
// parent's ID to a new process.
func TestWatchProcessSeesAReusedID(t *testing.T) {
	child := now()
	time.Sleep(50 * time.Millisecond) // creation times are not finer than the clock tick
	cmd := osexec.Command("ping", "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	gone, stop, err := watchProcess(cmd.Process.Pid, child)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !gone() {
		t.Fatal("a process newer than the child counts as its parent")
	}
}

// An ID that no process has means the parent has already ended.
func TestWatchProcessSeesNoProcess(t *testing.T) {
	cmd := osexec.Command("cmd", "/c", "exit")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	gone, stop, err := watchProcess(cmd.Process.Pid, now())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !gone() {
		t.Fatal("an ID that no process has does not count as ended")
	}
}

func TestWatchProcessNeedsAnID(t *testing.T) {
	for _, pid := range []int{0, -1} {
		if _, _, err := watchProcess(pid, now()); err == nil {
			t.Fatalf("pid %d: no error", pid)
		}
	}
}
