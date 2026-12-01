package main

import (
	"imece/internal/mcp"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentWritesTheCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	node := filepath.Join(t.TempDir(), "node")

	code, out, msg := exec(t, "agent", "claude", "--dir", node)
	if code != 0 || !strings.Contains(out, "claude mcp add --scope user --transport http imece http://127.0.0.1:7810/mcp") || !strings.Contains(out, "claude mcp add --scope user imece --") || !strings.Contains(out, node) ||
		!strings.Contains(out, "/imece-todo, /imece-project, /imece-claim and /imece-claim-loop") {
		t.Fatalf("agent claude: %d %q %s", code, out, msg)
	}
	give, err := os.ReadFile(filepath.Join(home, ".claude", "commands", "imece-todo.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, must := range []string{"description:", "$ARGUMENTS", "ASD-STE100", "imece_post", mcp.Texts{}.AgentMarkLine()} {
		if !strings.Contains(string(give), must) {
			t.Errorf("imece-todo.md lacks %q", must)
		}
	}
	work, err := os.ReadFile(filepath.Join(home, ".claude", "commands", "imece-claim.md"))
	if err != nil || !strings.Contains(string(work), "imece_next") || !strings.Contains(string(work), "$ARGUMENTS") {
		t.Fatalf("imece-claim.md: %s %v", work, err)
	}
	proj, err := os.ReadFile(filepath.Join(home, ".claude", "commands", "imece-project.md"))
	if err != nil || !strings.Contains(string(proj), "imece_post_many") || !strings.Contains(string(proj), "waves") || !strings.Contains(string(proj), "$ARGUMENTS") {
		t.Fatalf("imece-project.md: %s %v", proj, err)
	}
	loop, err := os.ReadFile(filepath.Join(home, ".claude", "commands", "imece-claim-loop.md"))
	if err != nil || !strings.Contains(string(loop), "go back to step 1") || !strings.Contains(string(loop), "$ARGUMENTS") {
		t.Fatalf("imece-claim-loop.md: %s %v", loop, err)
	}
	// The loop waits with this node's own wait command and gives each
	// subagent the path of the brief, not the brief.
	brief := filepath.Join(node, briefFile)
	for _, must := range []string{"wait --dir \"" + node + "\"", "Read the file " + brief, "If the count of idle rounds in sequence is 6, stop the loop", "--timeout 170"} {
		if !strings.Contains(string(loop), must) {
			t.Errorf("imece-claim-loop.md lacks %q", must)
		}
	}
	if strings.Contains(string(loop), "Brief for the subagent") || strings.Contains(string(loop), "imece_heartbeat") {
		t.Errorf("imece-claim-loop.md copies the brief:\n%s", loop)
	}
	if b, err := os.ReadFile(brief); err != nil || !strings.Contains(string(b), mcp.Texts{}.AgentMarkLine()) || !strings.Contains(string(b), "imece_submit") || !strings.Contains(string(b), `line "Tags:"`) {
		t.Fatalf("the brief file: %s %v", b, err)
	}
	if code, _, msg := exec(t, "agent", "claude", "--dir", node, "--idle-limit", "3"); code != 0 {
		t.Fatalf("--idle-limit 3: %d %s", code, msg)
	} else if loop, _ := os.ReadFile(filepath.Join(home, ".claude", "commands", "imece-claim-loop.md")); !strings.Contains(string(loop), "If the count of idle rounds in sequence is 3, stop the loop") {
		t.Errorf("--idle-limit 3 is not in the loop:\n%s", loop)
	}
	if code, _, _ := exec(t, "agent", "claude", "--dir", node, "--idle-limit", "0"); code != 2 {
		t.Errorf("--idle-limit 0: %d", code)
	}
	// A second run replaces its own files.
	if code, _, msg := exec(t, "agent", "claude", "--dir", node); code != 0 {
		t.Fatalf("second run: %d %s", code, msg)
	}

	// Cursor appends the text after the command itself: no placeholder.
	if code, out, msg := exec(t, "agent", "cursor", "--dir", node); code != 0 || !strings.Contains(out, "mcp.json") {
		t.Fatalf("agent cursor: %d %q %s", code, out, msg)
	}
	cursor, _ := os.ReadFile(filepath.Join(home, ".cursor", "commands", "imece-todo.md"))
	if strings.Contains(string(cursor), "$ARGUMENTS") || !strings.Contains(string(cursor), "the text after this command") {
		t.Fatalf("cursor's imece-todo.md:\n%s", cursor)
	}
	if code, out, _ := exec(t, "agent", "codex", "--dir", node); code != 0 || !strings.Contains(out, "/prompts:imece-todo") {
		t.Fatalf("agent codex: %d %q", code, out)
	}

	// Files of the old names go if imece wrote them, and stay if they are the user's.
	cmds := filepath.Join(home, ".claude", "commands")
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(cmds, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("imece-give.md", agentMark+"\nold")
	put("imece-work.md", "my own")
	if code, out, msg := exec(t, "agent", "claude", "--dir", node); code != 0 || !strings.Contains(out, "removed") {
		t.Fatalf("rename: %d %q %s", code, out, msg)
	}
	if _, err := os.Stat(filepath.Join(cmds, "imece-give.md")); err == nil {
		t.Fatal("the old imece-give.md was kept")
	}
	if _, err := os.Stat(filepath.Join(cmds, "imece-work.md")); err != nil {
		t.Fatal("the user's imece-work.md was removed")
	}

	// A file of the user's own is not replaced.
	mine := filepath.Join(home, ".claude", "commands", "imece-claim.md")
	if err := os.WriteFile(mine, []byte("my own"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, msg := exec(t, "agent", "claude", "--dir", node); code == 0 || !strings.Contains(msg, "not written by imece") {
		t.Fatalf("a user's file: %d %s", code, msg)
	}
	if code, _, _ := exec(t, "agent", "vim"); code != 2 {
		t.Fatalf("an unknown client: %d", code)
	}
}

func TestPromptsCopiesAndAgentUsesThem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("IMECE_PROMPTS", "")
	node := filepath.Join(t.TempDir(), "node")
	dir := filepath.Join(home, ".imece", "prompts")
	if code, out, msg := exec(t, "prompts"); code != 0 || !strings.Contains(out, dir) || !strings.Contains(out, "claim-loop") {
		t.Fatalf("prompts: %d %q %s", code, out, msg)
	}
	if code, _, _ := exec(t, "prompts", "nope"); code != 2 {
		t.Fatalf("an unknown text: %d", code)
	}
	if code, out, msg := exec(t, "prompts", "todo"); code != 0 || !strings.Contains(out, "wrote") {
		t.Fatalf("prompts todo: %d %q %s", code, out, msg)
	}
	if err := os.WriteFile(filepath.Join(dir, "todo.md"), []byte("MY TODO{{REQUEST}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := exec(t, "prompts", "todo"); code != 0 || !strings.Contains(out, "kept") {
		t.Fatalf("a second copy: %q", out)
	}
	if code, _, msg := exec(t, "agent", "claude", "--dir", node); code != 0 {
		t.Fatalf("agent: %s", msg)
	}
	todo, _ := os.ReadFile(filepath.Join(home, ".claude", "commands", "imece-todo.md"))
	own := mcp.Texts{Dir: dir}
	if !strings.Contains(string(todo), "MY TODO") || !strings.Contains(string(todo), own.AgentMarkLine()) || own.AgentMarkLine() == (mcp.Texts{}).AgentMarkLine() {
		t.Fatalf("imece-todo.md:\n%s", todo)
	}
}
