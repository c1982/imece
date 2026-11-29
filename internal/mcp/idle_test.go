package mcp

import (
	"strings"
	"testing"
)

// With no task open, imece_next sends the agent to the shell wait, which costs
// no tokens, instead of to another imece_next call.
func TestIdleAnswerPointsToTheShellWait(t *testing.T) {
	s := &Server{}
	if got := s.idleText(nextArgs{WaitSeconds: 50}); !strings.Contains(got, "Call imece_next again") || strings.Contains(got, " wait ") {
		t.Fatalf("without a wait command: %s", got)
	}
	s.SetWaitCommand(`"/opt/imece" wait --dir "/n"`)
	got := s.idleText(nextArgs{WaitSeconds: 50, Tags: []string{"go", "docs"}})
	for _, must := range []string{`"/opt/imece" wait --dir "/n" --tags go,docs`, "without using tokens", "after 30 minutes", "in the background", "--timeout", "call imece_next: it gives you that task at once", "cannot run shell commands"} {
		if !strings.Contains(got, must) {
			t.Errorf("idle answer lacks %q:\n%s", must, got)
		}
	}
}
