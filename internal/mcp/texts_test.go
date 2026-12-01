package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"imece/internal/localapi"
	"imece/internal/node"
	"imece/internal/proto"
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
	claim, _ := user.CommandText("claim", "")
	if !strings.Contains(claim, "MY CLAIM RULES") {
		t.Fatalf("claim-rules is not in the claim texts:\n%s", claim)
	}
	if user.TextsVersion() == def.TextsVersion() {
		t.Fatal("the version does not change with the texts")
	}
	// A user file can include a file of its own; an unknown include and a
	// loop stay as they are.
	put("todo", "Mine{{REQUEST}} {{> extra}} {{> nothing}} {{> todo}}")
	put("extra", "EXTRA")
	todo, _ := user.CommandText("todo", "")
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
	if got, _ := user.CommandText("project", "{{> extra}}"); strings.Contains(got, "EXTRA") {
		t.Fatalf("the request was expanded: %q", got)
	}
}

// The app's agent ends a task with a file (agent-finish.md), so its prompt
// holds the task and no imece call; /imece-claim keeps its own finish.
func TestTheAgentPromptEndsWithAFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-finish.md"), []byte("4. MY FINISH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	user := Texts{Dir: dir}
	job := node.Job{Owner: "OWNERKEY", Grant: proto.Grant{Attempt: 2, Task: proto.TaskSpec{ID: "t1", Title: "the title", Body: "the body"}}}
	in := localapi.InputsResponse{WorkDir: "/w/t1", InputsDir: "/w/t1/inputs"}
	got := user.AgentPrompt(job, in, nil, "/node", "A NOTE")
	claim, _ := user.CommandText("claim", "")
	for _, must := range []string{"MY FINISH", "the title", "the body", "attempt 2", "Work directory: /w/t1", "(/node)", "A NOTE"} {
		if !strings.Contains(got, must) {
			t.Errorf("the agent's prompt lacks %q:\n%s", must, got)
		}
	}
	if strings.Contains(claim, "MY FINISH") || !strings.Contains(claim, "imece_submit") {
		t.Error("the claim command does not keep its own finish")
	}
	for _, mustNot := range []string{"imece_", "{{", "Input files are in", "Calls for this task"} {
		if strings.Contains(got, mustNot) {
			t.Errorf("the agent's prompt has %q:\n%s", mustNot, got)
		}
	}
	// A code task: the agent commits with git, and needs no imece_commit.
	in.RepoDir, in.Base = "/w/t1/repo", "abc"
	if got := user.AgentPrompt(job, in, nil, "/node", ""); !strings.Contains(got, "commit them with git") || strings.Contains(got, "imece_") {
		t.Errorf("the agent's prompt for a code task:\n%s", got)
	}
}
