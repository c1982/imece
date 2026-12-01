package mcp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// The texts themselves are Markdown files in prompts/ (see texts.go):
// instructions.md, the prompts claim.md, claim-loop.md, todo.md and
// project.md, subagent-brief.md for a subagent of the loop, and the shared
// steps and rules they include. claim.md and subagent-brief.md share
// claim-steps.md and claim-rules.md, so a task is done in one way only; they
// differ in how long an agent waits when no task is open.

// DefaultIdleLimit is how many idle rounds (waits with no task) in sequence stop the
// "claim-loop" prompt when no other limit is given.
const DefaultIdleLimit = 6

// loopWaitSeconds are the wait times of the loop: the first wait, then one
// longer wait after each idle round, then the last time again and
// again. A task sets the loop back to the first time.
var loopWaitSeconds = []int{600, 1200, 1800}

// loopForegroundSeconds is the longest --timeout of a wait in the foreground.
// A host moves a longer command to the background (Claude Code does it after
// about 180 s); then the agent gets two notifications for one wait, and a wait
// can run on after the loop has stopped. A wait in the foreground ends with
// its call, so no wait of the loop runs on.
const loopForegroundSeconds = 170

// The "claim-loop" prompt (claim-loop.md) is one task after another, each in
// a subagent, so the context of this conversation does not grow with the
// tasks and a task from one party does not stay in view of the next. The
// agent of the conversation waits in a shell, which costs no tokens, and
// starts a subagent only when the node holds a task: a subagent costs its
// whole fixed context (system prompt, rules, tool schemas) even when it finds
// no task.

// LoopOptions is what the "claim-loop" prompt takes from the machine it runs
// on.
type LoopOptions struct {
	// WaitCmd is the shell command that waits for a task (imece wait with
	// the binary and --dir); "" gives a plain "imece wait".
	WaitCmd string
	// BriefFile is the absolute path of a file that holds the brief of the
	// subagent (see BriefText); the agent tells the subagent to read it, and
	// does not copy the brief into each start. "" puts the brief in the
	// prompt.
	BriefFile string
	// IdleLimit is how many idle rounds (waits with no task) in sequence stop the loop;
	// 0 or less gives DefaultIdleLimit.
	IdleLimit int
}

// BriefText is the content of LoopOptions.BriefFile: the brief of a subagent
// of the "claim-loop" prompt. Tags come in a line "Tags:" of the message that
// starts the subagent.
func (t Texts) BriefText() string {
	return strings.ReplaceAll(t.text("subagent-brief"), "{{TAGS}}", `, and the tags of the line "Tags:" in the message that told you to read this file, if there is one`)
}

// loopText renders the "claim-loop" prompt. waitTags is the text after the
// wait command about tags; briefTags is what the brief says about tags when
// it is in the prompt; tagLine tells the agent how to pass tags to a
// subagent.
func (t Texts) loopText(o LoopOptions, waitTags, briefTags, tagLine string) string {
	wait := o.WaitCmd
	if wait == "" {
		wait = "imece wait"
	}
	idle := o.IdleLimit
	if idle <= 0 {
		idle = DefaultIdleLimit
	}
	var times []string
	for i, sec := range loopWaitSeconds {
		when := "after " + strconv.Itoa(i) + " idle rounds in sequence"
		switch i {
		case 0:
			when = "at the start"
		case 1:
			when = "after one idle round"
		case len(loopWaitSeconds) - 1:
			when = "after " + strconv.Itoa(i) + " or more idle rounds in sequence"
		}
		calls := (sec + loopForegroundSeconds/2) / loopForegroundSeconds
		times = append(times, fmt.Sprintf("%d wait calls (about %d minutes) %s", calls, sec/60, when))
	}
	waits := strings.Join(times[:len(times)-1], ", ") + ", and " + times[len(times)-1]
	brief := ` Give it the brief below, word for word.` + tagLine + ` Do not read the task yourself.`
	briefText := "\nBrief for the subagent:\n---\n" + strings.ReplaceAll(t.text("subagent-brief"), "{{TAGS}}", briefTags) + "\n---\n"
	if o.BriefFile != "" {
		brief = ` Give it only this message: "Read the file ` + o.BriefFile + ` and do the steps in it."` + tagLine + ` Do not copy the brief into the message, and do not read the task yourself.`
		briefText = ""
	}
	r := strings.NewReplacer("{{WAIT}}", wait, "{{WAITTAGS}}", waitTags, "{{WAITS}}", waits,
		"{{FIRST}}", times[0][:strings.Index(times[0], " (")], "{{IDLE}}", strconv.Itoa(idle),
		"{{BRIEF}}", brief, "{{BRIEFTEXT}}", briefText, "{{FG}}", strconv.Itoa(loopForegroundSeconds))
	return r.Replace(t.text("claim-loop"))
}

type promptArg struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

type promptInfo struct {
	Name        string      `json:"name"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Arguments   []promptArg `json:"arguments"`
}

var prompts = []promptInfo{{
	Name:        "claim",
	Title:       "Work one task for the imece network",
	Description: "Take one task from another member, do it and hand in the result: imece_next, do the work, imece_submit. Then stop.",
	Arguments:   []promptArg{{Name: "tags", Description: "Comma-separated tags you offer; a task comes to you only if you list every tag it has. Optional."}},
}, {
	Name:        "claim-loop",
	Title:       "Work for the imece network, task after task",
	Description: "Wait for a task in a shell, then run the claim steps in a subagent for it, again and again, until you stop it or no task comes for a time.",
	Arguments: []promptArg{{Name: "tags", Description: "Comma-separated tags you offer; a task comes to you only if you list every tag it has. Optional."},
		{Name: "idle_limit", Description: "How many waits in sequence with no task stop the loop. Optional, default 6."}},
}, {
	Name:        "project",
	Title:       "Run a whole project on the imece network",
	Description: "Plan a project in waves of independent task cards, give each wave to the network, merge the accepted results into one branch, then start the next wave.",
	Arguments:   []promptArg{{Name: "request", Description: "The project, in your own words (for example: port this repository to Go). Optional: without it the agent asks."}},
}, {
	Name:        "todo",
	Title:       "Give work to the imece network",
	Description: "Cut a piece of work into task cards, post them to the network, then check and accept what comes back.",
	Arguments:   []promptArg{{Name: "request", Description: "The work to give out, in your own words. Optional: without it the agent asks."}},
}}

// getPrompt renders a prompt, or reports an unknown one.
func (s *Server) getPrompt(params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{codeInvalidParams, "prompts/get needs a prompt name", nil}
	}
	var text string
	switch p.Name {
	case "claim":
		text = strings.ReplaceAll(s.texts.text("claim"), "{{TAGS}}", tagsText(p.Arguments["tags"]))
	case "claim-loop":
		// No brief file here: the server does not write files, so the brief
		// is in the prompt. imece agent writes the file for its commands.
		o := LoopOptions{WaitCmd: s.waitCmd}
		if n, err := strconv.Atoi(strings.TrimSpace(p.Arguments["idle_limit"])); err == nil {
			o.IdleLimit = n
		}
		waitTags := ""
		if tags := tagList(p.Arguments["tags"]); len(tags) > 0 {
			waitTags = "Add --tags " + strings.Join(tags, ",") + " to it.\n"
		}
		text = s.texts.loopText(o, waitTags, tagsText(p.Arguments["tags"]), "")
	case "todo", "project":
		req := ". Ask me what the work is first."
		if r := strings.TrimSpace(p.Arguments["request"]); r != "" {
			req = ":\n\n" + r
		}
		text = strings.ReplaceAll(s.texts.text(p.Name), "{{REQUEST}}", req)
	default:
		return nil, &rpcError{codeInvalidParams, "unknown prompt: " + p.Name, nil}
	}
	var desc string
	for _, x := range prompts {
		if x.Name == p.Name {
			desc = x.Description
		}
	}
	return map[string]any{
		"description": desc,
		"messages": []map[string]any{{
			"role":    "user",
			"content": map[string]string{"type": "text", "text": text},
		}},
	}, nil
}

// tagList splits a comma-separated tags argument.
func tagList(arg string) []string {
	var list []string
	for _, x := range strings.Split(arg, ",") {
		if x = strings.TrimSpace(x); x != "" {
			list = append(list, x)
		}
	}
	return list
}

// tagsText renders the tags argument of the work prompt.
func tagsText(arg string) string {
	list := tagList(arg)
	if len(list) == 0 {
		return ""
	}
	raw, _ := json.Marshal(list)
	return " and tags " + string(raw)
}

// CommandText renders a prompt as a client's own command file ("imece-todo",
// "imece-claim", "imece-claim-loop", "imece-project"), for clients that run a command by a name the user types.
// arg is the client's placeholder for the text after the command, such as
// $ARGUMENTS; empty means the client adds that text after the prompt itself.
// loop is used by "claim-loop" only.
func (t Texts) CommandText(name, arg string, loop LoopOptions) (string, bool) {
	given := "the text after this command"
	if arg != "" {
		given = `"` + arg + `"`
	}
	switch name {
	case "claim":
		return strings.ReplaceAll(t.text("claim"), "{{TAGS}}", ". If "+given+" is a comma-separated list of tags, pass them as tags"), true
	case "claim-loop":
		// The subagent does not see the text after the command, so the agent
		// of the conversation adds the tags to the message that starts it.
		waitTags := "If " + given + " lists tags (comma-separated), add --tags <those tags> to it.\n"
		tagLine := " If " + given + ` lists tags (comma-separated), add one line under it: "Tags: <those tags>".`
		return t.loopText(loop, waitTags, `, and the tags of the line "Tags:" under this brief, if there is one`, tagLine), true
	case "todo", "project":
		req := ". The work is " + given + "; if it is empty, ask me what the work is first."
		if arg != "" {
			req = ":\n\n" + arg + "\n\nIf nothing is written above, ask me what the work is first."
		}
		return strings.ReplaceAll(t.text(name), "{{REQUEST}}", req), true
	}
	return "", false
}
