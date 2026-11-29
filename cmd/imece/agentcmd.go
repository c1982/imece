package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"imece/internal/launcher"
	"imece/internal/mcp"
)

// agentClient is where an MCP client keeps the user's own commands, and how
// the text after a command reaches the command's file.
type agentClient struct {
	dir     string // under the home directory
	arg     string // placeholder for the text after the command; "" if the client appends it
	front   bool   // the file starts with a description block
	call    string // how the user runs a command, with %s for its name
	connect string // how the MCP server is added, with %[1]s the binary, %[2]s the node directory, %[3]s the MCP address and %[4]s its token
}

var agentClients = map[string]agentClient{
	"claude": {dir: ".claude/commands", arg: "$ARGUMENTS", front: true, call: "/%s",
		connect: "Add the MCP server (once), to the running imece app:\n  claude mcp add --scope user --transport http imece %[3]s --header \"Authorization: Bearer %[4]s\"\nOr, with no app, as a program of the agent:\n  claude mcp add --scope user imece -- %[1]q mcp --dir %[2]q\n"},
	"cursor": {dir: ".cursor/commands", call: "/%s",
		connect: "Add the MCP server (once) to ~/.cursor/mcp.json, for the running imece app:\n  { \"mcpServers\": { \"imece\": { \"url\": \"%[3]s\", \"headers\": { \"Authorization\": \"Bearer %[4]s\" } } } }\nOr, with no app, as a program of the agent:\n  { \"mcpServers\": { \"imece\": { \"command\": %[1]q, \"args\": [\"mcp\", \"--dir\", %[2]q] } } }\n"},
	"codex": {dir: ".codex/prompts", arg: "$ARGUMENTS", front: true, call: "/prompts:%s",
		connect: "Add the MCP server (once) to ~/.codex/config.toml, for the running imece app:\n  [mcp_servers.imece]\n  url = \"%[3]s\"\n  http_headers = { \"Authorization\" = \"Bearer %[4]s\" }\n  tool_timeout_sec = 120\nOr, with no app, as a program of the agent:\n  [mcp_servers.imece]\n  command = %[1]q\n  args = [\"mcp\", \"--dir\", %[2]q]\n  tool_timeout_sec = 120\n"},
}

// agentCommands are the commands written for every client.
var agentCommands = []struct{ name, prompt, desc, hint string }{
	{"imece-todo", "todo", "Give work to the imece network: cut it into task cards, post them, check what comes back.", "<the work, in your words>"},
	{"imece-project", "project", "Run a whole project on the imece network: plan it in waves of task cards, give each wave out, merge the results.", "<the project, in your words>"},
	{"imece-claim", "claim", "Work for the imece network: take one task from another member, do it, then stop.", "[tags, comma-separated]"},
	{"imece-claim-loop", "claim-loop", "Work for the imece network, task after task: run the claim steps again for each new task.", "[tags, comma-separated]"},
}

// retiredCommands are names earlier versions wrote; imece agent removes them
// when it wrote them.
var retiredCommands = []string{"imece-give", "imece-work"}

// briefFile is the file in the node directory that holds the brief of a
// claim-loop subagent.
const briefFile = "claim-loop-brief.md"

// writeOwn writes a file imece wrote before, or a new one; it refuses to
// replace a file of the user's own.
func writeOwn(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && !bytes.Contains(old, []byte(agentMark)) {
		return fmt.Errorf("%s exists and was not written by imece; move it away and run this again", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// agentMark starts the first line of a file imece wrote; only such files
// are replaced.
const agentMark = mcp.AgentMark

// agentFiles are the files imece agent writes for each client, each with the
// command that writes it again; the MCP server says when one is out of date.
func agentFiles(home, bin, dir string) map[string]string {
	files := map[string]string{}
	for name, ac := range agentClients {
		fix := fmt.Sprintf("%q agent %s --dir %q", bin, name, dir)
		for _, cmd := range agentCommands {
			files[filepath.Join(home, filepath.FromSlash(ac.dir), cmd.name+".md")] = fix
		}
	}
	files[filepath.Join(dir, briefFile)] = fmt.Sprintf("%q agent <client> --dir %q", bin, dir)
	return files
}

func cmdAgent(_ context.Context, e env, args []string) error {
	c := newCLI("agent", e, false)
	idle := c.Int("idle-limit", mcp.DefaultIdleLimit, "waits in sequence with no task that stop /imece-claim-loop")
	if err := c.parse(args); err != nil {
		return err
	}
	if err := c.positional(1, 1); err != nil {
		return err
	}
	ac, ok := agentClients[c.args[0]]
	if !ok {
		return usagef("unknown client %q: use claude, cursor or codex", c.args[0])
	}
	dir, err := c.nodeDir()
	if err != nil {
		return err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	if *idle <= 0 {
		return usagef("--idle-limit must be more than 0")
	}
	// The brief of a claim-loop subagent is a file, so the loop gives each
	// subagent one line and not the whole brief again. It is in the node
	// directory, not with the commands, where it would be a command.
	brief := filepath.Join(dir, briefFile)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	texts := mcp.Texts{Dir: textsDir()}
	if err := writeOwn(brief, []byte(texts.AgentMarkLine()+"\n\n"+texts.BriefText()+"\n")); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "wrote %s\n", brief)
	loop := mcp.LoopOptions{WaitCmd: fmt.Sprintf("%q wait --dir %q", bin, dir), BriefFile: brief, IdleLimit: *idle}
	target := filepath.Join(home, filepath.FromSlash(ac.dir))
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	for _, cmd := range agentCommands {
		text, _ := texts.CommandText(cmd.prompt, ac.arg, loop)
		var b bytes.Buffer
		if ac.front {
			fmt.Fprintf(&b, "---\ndescription: %q\nargument-hint: %q\n---\n", cmd.desc, cmd.hint)
		}
		b.WriteString(texts.AgentMarkLine() + "\n\n" + text + "\n")
		path := filepath.Join(target, cmd.name+".md")
		if err := writeOwn(path, b.Bytes()); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "wrote %s\n", path)
	}
	for _, name := range retiredCommands {
		path := filepath.Join(target, name+".md")
		if old, err := os.ReadFile(path); err == nil && bytes.Contains(old, []byte(agentMark)) {
			if err := os.Remove(path); err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "removed %s (renamed)\n", path)
		}
	}
	token, err := launcher.MCPToken(dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "\n"+ac.connect, bin, dir, launcher.MCPURL(dir), token)
	fmt.Fprintf(e.stdout, "The token (in %s, for you only) opens the MCP address and nothing else.\n", filepath.Join(dir, launcher.MCPTokenFile))
	var calls []string
	for _, cmd := range agentCommands {
		calls = append(calls, fmt.Sprintf(ac.call, cmd.name))
	}
	list := calls[0]
	if n := len(calls); n > 1 {
		list = strings.Join(calls[:n-1], ", ") + " and " + calls[n-1]
	}
	fmt.Fprintf(e.stdout, "\nThen, in the agent: %s.\n", list)
	return nil
}
