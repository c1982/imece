package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextsFromDir(t *testing.T) {
	dir := t.TempDir()
	def := Texts{}
	user := Texts{Dir: dir}
	if user.text("instructions") != def.text("instructions") || user.TextsVersion() != def.TextsVersion() {
		t.Fatal("an empty folder changes the texts")
	}
	for _, name := range TextNames() {
		if got := def.text(name); strings.Contains(got, "{{>") {
			t.Errorf("%s keeps an include: %q", name, got)
		}
	}
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A user file replaces the built-in one; Windows line ends and the last
	// line end do not count.
	put("instructions", "Only my rules.\r\nSecond line.\r\n")
	if got := user.text("instructions"); got != "Only my rules.\nSecond line." {
		t.Fatalf("instructions: %q", got)
	}
	// A shared file changes every text that includes it, and the version.
	put("claim-rules", "MY CLAIM RULES")
	claim, _ := user.CommandText("claim", "", LoopOptions{})
	if !strings.Contains(claim, "MY CLAIM RULES") || !strings.Contains(user.BriefText(), "MY CLAIM RULES") {
		t.Fatalf("claim-rules is not in the claim texts:\n%s", claim)
	}
	if user.TextsVersion() == def.TextsVersion() {
		t.Fatal("the version does not change with the texts")
	}
	// A user file can include a file of its own; an unknown include and a
	// loop stay as they are.
	put("todo", "Mine{{REQUEST}} {{> extra}} {{> nothing}} {{> todo}}")
	put("extra", "EXTRA")
	todo, _ := user.CommandText("todo", "", LoopOptions{})
	if !strings.HasPrefix(todo, "Mine. The work is") || !strings.Contains(todo, "EXTRA") || !strings.Contains(todo, "{{> nothing}}") {
		t.Fatalf("todo: %q", todo)
	}
	s := &Server{}
	s.SetTextsDir(dir)
	if !strings.HasPrefix(s.instructions(), "Only my rules.") {
		t.Fatalf("the server does not use the folder: %q", s.instructions())
	}
	// A request is put in after the includes: a mark in it stays text.
	put("project", "Do{{REQUEST}}")
	if got, _ := user.CommandText("project", "{{> extra}}", LoopOptions{}); strings.Contains(got, "EXTRA") {
		t.Fatalf("the request was expanded: %q", got)
	}
}
