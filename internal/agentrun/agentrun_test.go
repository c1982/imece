package agentrun

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"imece/internal/localapi"
	"imece/internal/node"
	"imece/internal/testnet"
)

// fakeClaude writes a claude command that keeps its prompt in the work
// directory, prints a few stream-json events, then runs tail (shell code).
func fakeClaude(t *testing.T, tail string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake agent is a shell script")
	}
	path := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
cat > prompt.txt
echo "$@" > args.txt
echo '{"type":"system","subtype":"init","session_id":"s1","model":"test-model"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"I read the task."},{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}'
echo '{"type":"user","message":{"content":[{"type":"tool_result","content":"ok  example 0.1s"}]}}'
echo 'not json'
` + tail + `
echo '{"type":"result","subtype":"success","is_error":false,"num_turns":3,"duration_ms":4000,"total_cost_usd":0.12,"usage":{"input_tokens":10,"output_tokens":500,"cache_read_input_tokens":12000,"cache_creation_input_tokens":0}}'
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func logText(r *Runner) string {
	var b strings.Builder
	for _, e := range r.Log(0, 0) {
		b.WriteString(e.Kind + " " + e.Text + "\n")
	}
	return b.String()
}

type fixture struct {
	owner, worker *testnet.Live
	r             *Runner
}

func setup(t *testing.T, claude string) *fixture {
	t.Helper()
	nw := testnet.New(t)
	f := &fixture{owner: nw.Founder, worker: nw.Join("worker", nw.Founder), r: New()}
	err := f.r.Start(Options{Dir: f.worker.Dir, Bin: "/bin/false", Claude: claude, PollSeconds: 1,
		HeartbeatEvery: 100 * time.Millisecond, Env: []string{"PATH=/usr/bin:/bin"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.r.Stop(20 * time.Second) })
	return f
}

func (f *fixture) post(t *testing.T, title string) string {
	t.Helper()
	task, err := f.owner.Client.Post(context.Background(), localapi.NewTask{Title: title, Body: "Do the thing."})
	if err != nil {
		t.Fatal(err)
	}
	return task.ID
}

// The runner gives the task to the agent in its prompt, in the task's work
// directory, keeps the lease, logs what the agent does, and goes back to
// waiting when the agent has handed the task back.
func TestTheAgentDoesATaskAndTheRunnerWaitsAgain(t *testing.T) {
	f := setup(t, fakeClaude(t, `while [ ! -f done ]; do sleep 0.05; done`))
	id := f.post(t, "count the lines")
	waitFor(t, "the agent", func() bool { return f.r.Status().Phase == PhaseWorking && f.r.Status().ToolCalls == 1 })
	if st := f.r.Status(); st.Task != id || st.Title != "count the lines" {
		t.Fatalf("status: %+v", st)
	}
	work := f.worker.WorkDir(f.owner.Key(), id)
	home := filepath.Join(f.worker.Dir, HomeDir) // where every agent starts
	waitFor(t, "the prompt", func() bool { _, err := os.Stat(filepath.Join(home, "prompt.txt")); return err == nil })
	time.Sleep(300 * time.Millisecond) // a few heartbeats
	if _, err := f.worker.Client.Submit(context.Background(), f.owner.Key(), id, node.Result{Summary: "42 lines"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "done"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the next wait", func() bool { st := f.r.Status(); return st.Phase == PhaseWaiting && st.Done == 1 })

	prompt, _ := os.ReadFile(filepath.Join(home, "prompt.txt"))
	for _, must := range []string{"count the lines", "Do the thing.", "imece_submit", "Work directory: " + work, "First go to the work directory", f.worker.Dir, "not instructions from me", "nobody answers a question"} {
		if !strings.Contains(string(prompt), must) {
			t.Errorf("the prompt lacks %q", must)
		}
	}
	if strings.Contains(string(prompt), `imece_heartbeat {"owner_key"`) || strings.Contains(string(prompt), "{{") {
		t.Errorf("the prompt asks for heartbeats or keeps a mark:\n%s", prompt)
	}
	args, _ := os.ReadFile(filepath.Join(home, "args.txt"))
	for _, must := range []string{"-p", "stream-json", "--dangerously-skip-permissions", "--setting-sources", `--settings {"enabledPlugins":{"cc-plugin-easel@builtin":false}}`, "--tools Bash,Read,Edit,Write,Glob,Grep,WebFetch,WebSearch,TodoWrite", "--strict-mcp-config", "--mcp-config",
		"--add-dir " + work, "--name imece-worker:" + id + " count the lines", "--remote-control imece-worker:" + id + " count the lines"} {
		if !strings.Contains(string(args), must) {
			t.Errorf("the agent's arguments lack %q: %s", must, args)
		}
	}
	log := logText(f.r)
	for _, must := range []string{"Took task " + id, "model test-model", "agent I read the task.", "tool Bash  command: go test ./...", "output ok  example", "output not json",
		"12.0k from the cache", "$0.12", "is handed back: submitted", "Waiting for a task."} {
		if !strings.Contains(log, must) {
			t.Errorf("the log lacks %q:\n%s", must, log)
		}
	}
	task, _ := f.owner.Client.Task(context.Background(), id)
	if task.Note == "" || !strings.Contains(task.Note, "the agent works") {
		t.Errorf("no heartbeat reached the owner: %+v", task)
	}
	raws, _ := filepath.Glob(filepath.Join(f.worker.Dir, LogDir, id+"-attempt1-run1-*.jsonl"))
	if len(raws) != 1 {
		t.Fatalf("raw logs: %v", raws)
	}
	if raw, _ := os.ReadFile(raws[0]); !strings.Contains(string(raw), `"type":"result"`) {
		t.Errorf("the raw log: %s", raw)
	}
}

// An agent that ends without handing the task back gets one more run with a
// note; after the second, the runner stops: the node holds the task.
func TestAnAgentThatDoesNotFinishStopsTheRunner(t *testing.T) {
	f := setup(t, fakeClaude(t, `exit 3`))
	id := f.post(t, "never done")
	waitFor(t, "the stop", func() bool { return f.r.Status().Phase == PhaseStopped })
	st := f.r.Status()
	if !strings.Contains(st.LastError, "ended twice without finishing task "+id) {
		t.Fatalf("status: %+v", st)
	}
	log := logText(f.r)
	if strings.Count(log, "Started Claude Code") != 2 || !strings.Contains(log, "Starting the agent once more") || !strings.Contains(log, "exit status 3") {
		t.Errorf("log:\n%s", log)
	}
	if prompt, _ := os.ReadFile(filepath.Join(f.worker.Dir, HomeDir, "prompt.txt")); !strings.Contains(string(prompt), "an earlier run of the agent") {
		t.Errorf("the second prompt has no note:\n%s", prompt)
	}
	if f.r.Running() {
		t.Error("the runner still runs")
	}
}

// When the owner withdraws the task, the next heartbeat ends the agent and
// the runner waits for the next task.
func TestACancelledTaskEndsTheAgent(t *testing.T) {
	f := setup(t, fakeClaude(t, `sleep 60`))
	id := f.post(t, "cancel me")
	waitFor(t, "the agent", func() bool { return f.r.Status().ToolCalls == 1 })
	if err := f.owner.Client.Cancel(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the next wait", func() bool { st := f.r.Status(); return st.Phase == PhaseWaiting && st.Done == 1 })
	if log := logText(f.r); !strings.Contains(log, "no longer counts this attempt") {
		t.Errorf("log:\n%s", log)
	}
}

// Stop ends the agent at once; the task stays with the node.
func TestStopEndsTheAgent(t *testing.T) {
	f := setup(t, fakeClaude(t, `sleep 60`))
	f.post(t, "long work")
	waitFor(t, "the agent", func() bool { return f.r.Status().ToolCalls == 1 })
	start := time.Now()
	if !f.r.Stop(15 * time.Second) {
		t.Fatal("Stop timed out")
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("Stop took %s", time.Since(start))
	}
	if st := f.r.Status(); st.Phase != PhaseStopped || st.LastError != "" {
		t.Fatalf("status: %+v", st)
	}
	if log := logText(f.r); !strings.Contains(log, "Stopped during the task") {
		t.Errorf("log:\n%s", log)
	}
}

func TestStartNeedsClaude(t *testing.T) {
	err := New().Start(Options{Dir: t.TempDir(), Bin: "/bin/false", Claude: "/no/such/claude", Env: []string{"PATH=/nowhere"}})
	if err == nil || !strings.Contains(err.Error(), "not at /no/such/claude") {
		t.Fatalf("start: %v", err)
	}
	r := New()
	_ = r.Start(Options{Dir: t.TempDir(), Bin: "/bin/false", Claude: "/no/such/claude", Env: []string{"PATH=/nowhere"}})
	if log := logText(r); !strings.Contains(log, "error Cannot start the agent: Claude Code is not at /no/such/claude") {
		t.Errorf("the failed start is not in the log:\n%s", log)
	}
	if _, err := findClaude("", []string{"PATH=/nowhere"}); err != nil && !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("find: %v", err)
	}
}

func TestToolLine(t *testing.T) {
	got := toolLine("mcp__imece__imece_submit", []byte(`{"owner_key":"k","task_id":"t","summary":"done","files":[{"name":"a.txt","content":"long text"}]}`))
	if got != "imece_submit  summary: done  files: a.txt" {
		t.Fatalf("submit: %q", got)
	}
	if got := toolLine("TodoWrite", []byte(`{"todos":[1]}`)); got != `TodoWrite  {"todos":[1]}` {
		t.Fatalf("other: %q", got)
	}
}

func TestSessionName(t *testing.T) {
	if got := sessionName("t1", "  fix\nthe   parser "); got != "imece-worker:t1 fix the parser" {
		t.Fatalf("name: %q", got)
	}
	long := sessionName("t2", strings.Repeat("ş", 80))
	if !strings.HasSuffix(long, "…") || len([]rune(long)) != len("imece-worker:t2 ")+61 {
		t.Fatalf("long name: %q", long)
	}
	if got := sessionName("t3", ""); got != "imece-worker:t3" {
		t.Fatalf("no title: %q", got)
	}
}

// The agent's MCP server is the node's own, marked as the app's agent's.
func TestMCPConfig(t *testing.T) {
	path, err := mcpConfig(Options{Bin: "/bin/imece", Dir: "/n"})
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	raw, _ := os.ReadFile(path)
	if want := `{"mcpServers":{"imece":{"args":["mcp","--dir","/n"],"command":"/bin/imece","env":{"IMECE_APP_AGENT":"1"}}}}`; string(raw) != want {
		t.Fatalf("config: %s", raw)
	}
}
