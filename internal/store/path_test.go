package store

import (
	"os"
	"path/filepath"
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

func TestDSNRejectsQuestionMark(t *testing.T) {
	if _, err := dsn(filepath.Join(t.TempDir(), "a?b", "node.db")); err == nil {
		t.Fatal("a path with ? was accepted")
	}
}
