package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A path with a space (macOS "Application Support", a Windows user name) must
// hold the database itself, not a sibling folder with %20 in its name.
func TestOpenInAFolderWithASpace(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "Application Support", "node.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no database at %s: %v", path, err)
	}
	if _, err := os.Stat(filepath.Join(base, "Application%20Support")); err == nil {
		t.Fatal("the database went to a folder named Application%20Support")
	}
}

// On Windows the DSN holds the drive path as C:/dir. With a leading "/"
// Stoolap opens /C:/dir, and Windows rejects that name (os error 123).
func TestDSNKeepsTheDriveOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a Windows path")
	}
	got, err := dsn(`C:\data\node.db`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "file://C:/data/node.db?sync_mode=full"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDSNRejectsQuestionMark(t *testing.T) {
	if _, err := dsn(filepath.Join(t.TempDir(), "a?b", "node.db")); err == nil {
		t.Fatal("a path with ? was accepted")
	}
}
