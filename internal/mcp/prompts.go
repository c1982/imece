package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"imece/internal/identity"
	"imece/internal/localapi"
	"imece/internal/node"
)

// The texts themselves are Markdown files in prompts/ (see texts.go):
// instructions.md, the prompts claim.md, todo.md and project.md,
// agent-task.md for the agent the imece app runs for each task, and the shared
// steps and rules they include. The app's agent ends a task with a file
// (agent-finish.md), /imece-claim with the imece tools (claim-finish.md);
// both say the same about when to submit, block or release.

// AgentPrompt is the whole prompt of the agent that the imece app runs for one
// task (see package agentrun): the steps and rules of agent-task.md, then the
// task as imece_next gives it, without the imece calls: the agent ends the
// task with a file, and the app keeps the lease.
// in is where the task's files are; note, when not empty, is put in before
// the task; nodeDir is the node folder the agent must keep out of.
func (t Texts) AgentPrompt(job node.Job, in localapi.InputsResponse, names map[identity.PublicKey]string, nodeDir, note string) string {
	task := renderJob(job, nameBook(names), false) + "\n" + renderInputs(in, nil, len(job.Grant.Task.Inputs), true)
	if note != "" {
		note = "\n" + note + "\n"
	}
	return strings.NewReplacer("{{NODE_DIR}}", nodeDir, "{{NOTE}}", note, "{{TASK}}", task).Replace(t.text("agent-task"))
}

// Names labels this node and its peers by key, best effort: a failure gives
// fewer labels.
func Names(ctx context.Context, api *localapi.Client) map[identity.PublicKey]string {
	return (&Server{api: api}).names(ctx)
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
// "imece-claim", "imece-project"), for clients that run a command by a name the user types.
// arg is the client's placeholder for the text after the command, such as
// $ARGUMENTS; empty means the client adds that text after the prompt itself.
func (t Texts) CommandText(name, arg string) (string, bool) {
	given := "the text after this command"
	if arg != "" {
		given = `"` + arg + `"`
	}
	switch name {
	case "claim":
		return strings.ReplaceAll(t.text("claim"), "{{TAGS}}", ". If "+given+" is a comma-separated list of tags, pass them as tags"), true
	case "todo", "project":
		req := ". The work is " + given + "; if it is empty, ask me what the work is first."
		if arg != "" {
			req = ":\n\n" + arg + "\n\nIf nothing is written above, ask me what the work is first."
		}
		return strings.ReplaceAll(t.text(name), "{{REQUEST}}", req), true
	}
	return "", false
}
