package agentrun

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"imece/internal/localapi"
	"imece/internal/node"
)

// LogDir is the folder in the node folder that keeps the full output of each
// agent run (Claude Code's stream-json, one event a line), next to the log
// the app shows, which has only the start of each text.
const LogDir = "agent-logs"

// agentTools are the built-in tools of Claude Code the agent gets: what a
// code or research task needs. Each tool's schema is sent on every turn, and
// with the full set Claude Code also defers the imece tools behind a tool
// search, which costs one more turn. With this set a turn reads about 18k
// tokens of fixed context instead of about 25k, and the imece tools are there
// at once.
const agentTools = "Bash,Read,Edit,Write,Glob,Grep,WebFetch,WebSearch,TodoWrite"

// agentSettings turns off a built-in plugin of Claude Code that does not load
// at the same moment in every run: when it is there in one run and not in the
// next, the system prompt differs and the prompt cache breaks early (measured:
// about 7k tokens written for each task instead of about 2k). The agent does
// not use it (it draws charts).
const agentSettings = `{"enabledPlugins":{"cc-plugin-easel@builtin":false}}`

// AppAgentEnv is set for the imece MCP server of the app's agent.
const AppAgentEnv = "IMECE_APP_AGENT"

// HomeDir is the folder in the node folder where every agent starts. Claude
// Code writes its current directory into the system prompt; with the same
// directory for every task, a new agent reads that prompt from the prompt
// cache of the last one (measured: about 2k tokens written instead of about
// 5k). The task's work directory comes with --add-dir, and the agent goes
// there first.
const HomeDir = "agent-home"

// sessionName is the name of an agent's Claude Code session: imece-worker:,
// the task and the start of its title (text from another node, on one line).
func sessionName(id, title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if r := []rune(title); len(r) > 60 {
		title = string(r[:60]) + "…"
	}
	return strings.TrimSpace("imece-worker:" + id + " " + title)
}

// runResult is how an agent run ended.
type runResult struct {
	err string // why the process failed, if it did
}

// runClaude runs one headless Claude Code for the task and logs what it does.
// It renews the lease while the agent works, and ends the agent when the
// owner no longer counts the attempt.
func (r *Runner) runClaude(ctx context.Context, o Options, api *localapi.Client, claude string, env []string, job node.Job, workDir, prompt string, run int) runResult {
	id := job.Grant.Task.ID
	cfg, err := mcpConfig(o)
	if err != nil {
		return runResult{err: err.Error()}
	}
	defer os.Remove(cfg)
	logs := filepath.Join(o.Dir, LogDir)
	if err := ensureDir(logs); err != nil {
		return runResult{err: err.Error()}
	}
	rawPath := filepath.Join(logs, fmt.Sprintf("%s-attempt%d-run%d-%s.jsonl", id, job.Grant.Attempt, run, time.Now().UTC().Format("20060102T150405Z")))
	raw, err := os.OpenFile(rawPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return runResult{err: err.Error()}
	}
	defer raw.Close()

	actx, stop := context.WithCancel(ctx)
	defer stop()
	// --setting-sources "" keeps the user's own settings out (hooks, plugins,
	// CLAUDE.md): a hook that rewrites commands or sets the reply language
	// must not change how a task is done. The login (OAuth) still works.
	home := filepath.Join(o.Dir, HomeDir)
	if err := ensureDir(home); err != nil {
		return runResult{err: err.Error()}
	}
	name := sessionName(id, job.Grant.Task.Title)
	cmd := exec.CommandContext(actx, claude, "-p",
		"--output-format", "stream-json", "--verbose",
		"--dangerously-skip-permissions",
		"--setting-sources", "", "--settings", agentSettings,
		"--tools", agentTools,
		"--strict-mcp-config", "--mcp-config", cfg,
		"--add-dir", workDir,
		"--name", name,
		"--remote-control", name)
	cmd.Dir = home
	cmd.Env = env
	cmd.Stdin = strings.NewReader(prompt)
	setGroup(cmd)
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return runResult{err: err.Error()}
	}
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return runResult{err: "cannot start " + claude + ": " + err.Error()}
	}
	r.addf(id, "info", "Started Claude Code (run %d). Full output: %s", run, rawPath)

	// The lease: the runner sends the heartbeat, the agent never does.
	var lost bool
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		every := o.HeartbeatEvery
		if every <= 0 {
			every = 5 * time.Minute
		}
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-actx.Done():
				return
			case <-tick.C:
			}
			calls := r.Status().ToolCalls
			_, err := api.Heartbeat(actx, job.Owner, id, fmt.Sprintf("the agent works (%d tool calls)", calls))
			switch {
			case err == nil, actx.Err() != nil:
			case strings.Contains(err.Error(), "no longer counts this attempt"):
				r.add(id, "error", "The owner no longer counts this attempt (cancelled, or given to another worker). Ending the agent.")
				lost = true
				stop()
				return
			case strings.Contains(err.Error(), "no such running job"):
				return // the agent has handed the task back
			default:
				r.add(id, "error", "Heartbeat failed: "+err.Error()+" (the work goes on)")
			}
		}
	}()

	p := parser{r: r, task: id}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		_, _ = raw.Write(append(append([]byte(nil), line...), '\n'))
		p.line(line)
	}
	werr := cmd.Wait()
	stop()
	hbWG.Wait()
	res := runResult{}
	if lost {
		return res
	}
	if werr != nil && ctx.Err() == nil {
		res.err = werr.Error()
		if s := strings.TrimSpace(stderr.String()); s != "" {
			res.err += ": " + clip(s, 600)
		}
	}
	if p.failure != "" && res.err == "" {
		res.err = p.failure
	}
	return res
}

// mcpConfig writes the agent's MCP configuration: the imece server of this
// node and nothing else (with --strict-mcp-config, the user's other servers
// stay out). It holds no secret.
func mcpConfig(o Options) (string, error) {
	cfg := map[string]any{"mcpServers": map[string]any{
		"imece": map[string]any{"command": o.Bin, "args": []string{"mcp", "--dir", o.Dir}, "env": map[string]string{AppAgentEnv: "1"}},
	}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "imece-agent-mcp-*.json")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), f.Close()
}

// tail keeps the last 8 KB written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 8<<10 {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-8<<10:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

var _ io.Writer = (*tail)(nil)

// clip shortens s to n bytes, on a rune boundary, and says that it did.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n] + fmt.Sprintf(" … (%d more bytes)", len(s)-n)
}

// ---------- Claude Code's stream-json ----------

// event is one line of `claude -p --output-format stream-json --verbose`.
type event struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	Model     string `json:"model"`
	SessionID string `json:"session_id"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Result     string  `json:"result"`
	IsError    bool    `json:"is_error"`
	NumTurns   int     `json:"num_turns"`
	DurationMS int64   `json:"duration_ms"`
	CostUSD    float64 `json:"total_cost_usd"`
	Usage      struct {
		Input         int64 `json:"input_tokens"`
		Output        int64 `json:"output_tokens"`
		CacheRead     int64 `json:"cache_read_input_tokens"`
		CacheCreation int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

type block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"is_error"`
}

// parser turns the events into log entries.
type parser struct {
	r       *Runner
	task    string
	failure string // the error of the result event, if any
}

func (p *parser) line(raw []byte) {
	var ev event
	if err := json.Unmarshal(raw, &ev); err != nil {
		if s := strings.TrimSpace(string(raw)); s != "" {
			p.r.add(p.task, "output", clip(s, 600))
		}
		return
	}
	switch ev.Type {
	case "system":
		if ev.Subtype == "init" {
			p.r.addf(p.task, "info", "Claude Code session %s, model %s.", ev.SessionID, ev.Model)
		}
	case "assistant":
		for _, b := range blocks(ev.Message.Content) {
			switch b.Type {
			case "text":
				if s := strings.TrimSpace(b.Text); s != "" {
					p.r.add(p.task, "agent", clip(s, 4000))
				}
			case "tool_use":
				p.r.set(func(s *Status) { s.ToolCalls++ })
				p.r.add(p.task, "tool", toolLine(b.Name, b.Input))
			}
		}
	case "user":
		for _, b := range blocks(ev.Message.Content) {
			if b.Type != "tool_result" {
				continue
			}
			kind := "output"
			if b.IsError {
				kind = "error"
			}
			if s := strings.TrimSpace(resultText(b.Content)); s != "" {
				p.r.add(p.task, kind, clip(s, 800))
			}
		}
	case "result":
		in := ev.Usage.Input + ev.Usage.CacheRead + ev.Usage.CacheCreation
		p.r.addf(p.task, "result", "The agent ended after %s, %d turns: %s tokens in (%s from the cache), %s out, $%.2f.",
			(time.Duration(ev.DurationMS) * time.Millisecond).Round(time.Second), ev.NumTurns,
			count(in), count(ev.Usage.CacheRead), count(ev.Usage.Output), ev.CostUSD)
		if ev.IsError || (ev.Subtype != "" && ev.Subtype != "success") {
			p.failure = strings.TrimSpace(ev.Subtype + " " + clip(ev.Result, 600))
			p.r.add(p.task, "error", "Claude Code reports an error: "+p.failure)
		}
	}
}

// blocks reads message content: an array of blocks, or a plain string.
func blocks(raw json.RawMessage) []block {
	var bs []block
	if json.Unmarshal(raw, &bs) == nil {
		return bs
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []block{{Type: "text", Text: s}}
	}
	return nil
}

// resultText is the text of a tool result: a string, or text blocks.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []string
	for _, b := range blocks(raw) {
		if b.Text != "" {
			parts = append(parts, b.Text)
		} else if b.Type != "" {
			parts = append(parts, "["+b.Type+"]")
		}
	}
	return strings.Join(parts, "\n")
}

// toolKeys are the inputs that say most about a call, in order of choice.
var toolKeys = []string{"command", "file_path", "path", "pattern", "url", "query", "description", "summary", "question", "reason", "message", "prompt"}

// toolLine is a call in one line: the tool and its telling inputs. The text
// of an output file stays out; its name is enough.
func toolLine(name string, input json.RawMessage) string {
	name = strings.TrimPrefix(name, "mcp__imece__")
	var in map[string]any
	if json.Unmarshal(input, &in) != nil || len(in) == 0 {
		return name
	}
	var parts []string
	for _, k := range toolKeys {
		if v, ok := in[k]; ok {
			parts = append(parts, k+": "+fmt.Sprint(v))
		}
	}
	if files, ok := in["files"].([]any); ok {
		var names []string
		for _, f := range files {
			if m, ok := f.(map[string]any); ok {
				if n, _ := m["name"].(string); n != "" {
					names = append(names, n)
				} else if n, _ := m["path"].(string); n != "" {
					names = append(names, n)
				}
			}
		}
		parts = append(parts, "files: "+strings.Join(names, ", "))
	}
	if len(parts) == 0 {
		compact, _ := json.Marshal(in) // keys in sorted order
		parts = append(parts, clip(string(compact), 300))
	}
	return clip(name+"  "+strings.Join(parts, "  "), 600)
}

// count shows a token count: 950, 12.3k, 1.2M.
func count(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
