package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"imece/internal/agentrun"
	"imece/internal/localapi"
	"imece/internal/mcp"
)

// remote runs a command that talks to the daemon. fn returns the value to
// show and how to print it for a person.
func remote(ctx context.Context, e env, name string, args []string, pos [2]int,
	setup func(c *cli), fn func(ctx context.Context, c *cli, api *localapi.Client) (any, func(env), error)) error {
	c := newCLI(name, e, true)
	if setup != nil {
		setup(c)
	}
	if err := c.parse(args); err != nil {
		return err
	}
	if err := c.positional(pos[0], pos[1]); err != nil {
		return err
	}
	api, err := c.client()
	if err != nil {
		return err
	}
	val, human, err := fn(ctx, c, api)
	if err != nil {
		return err
	}
	if c.json {
		enc := json.NewEncoder(e.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(val)
	}
	if human != nil {
		human(e)
	}
	return nil
}

type simple func(ctx context.Context, c *cli, api *localapi.Client) (any, func(env), error)

func say(format string, a ...any) func(env) {
	return func(e env) { fmt.Fprintf(e.stdout, format+"\n", a...) }
}

func cmdStatus(ctx context.Context, e env, args []string) error {
	return remote(ctx, e, "status", args, [2]int{0, 0}, nil, func(ctx context.Context, _ *cli, api *localapi.Client) (any, func(env), error) {
		st, err := api.Status(ctx)
		return st, func(e env) { printStatus(e, st) }, err
	})
}

func cmdPeers(ctx context.Context, e env, args []string) error {
	return remote(ctx, e, "peers", args, [2]int{0, 0}, nil, func(ctx context.Context, _ *cli, api *localapi.Client) (any, func(env), error) {
		ps, err := api.Peers(ctx)
		return ps, func(e env) { printPeers(e, ps) }, err
	})
}

func readBody(e env, body, file string) (string, error) {
	if file == "" {
		return body, nil
	}
	if file == "-" {
		raw, err := readAll(e.stdin)
		return string(raw), err
	}
	raw, err := os.ReadFile(file)
	return string(raw), err
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func cmdTasks(ctx context.Context, e env, args []string) error {
	var status string
	return remote(ctx, e, "tasks", args, [2]int{0, 1}, func(c *cli) {
		c.StringVar(&status, "status", "", "only these statuses, comma separated")
	}, func(ctx context.Context, c *cli, api *localapi.Client) (any, func(env), error) {
		if len(c.args) == 1 {
			t, err := api.Task(ctx, c.args[0])
			return t, func(e env) { printTask(e, t) }, err
		}
		ts, err := api.Tasks(ctx, splitList(status)...)
		return ts, func(e env) { printTasks(e, ts) }, err
	})
}

// byID builds the commands that act on one task of the queue.
func byID(name, done string, act func(ctx context.Context, api *localapi.Client, id string) error) func(context.Context, env, []string) error {
	return func(ctx context.Context, e env, args []string) error {
		return remote(ctx, e, name, args, [2]int{1, 1}, nil, func(ctx context.Context, c *cli, api *localapi.Client) (any, func(env), error) {
			err := act(ctx, api, c.args[0])
			return map[string]bool{"ok": err == nil}, say(done, c.args[0]), err
		})
	}
}

var (
	cmdAccept = byID("accept", "Accepted task %s.", func(ctx context.Context, api *localapi.Client, id string) error {
		_, err := api.Accept(ctx, id)
		return err
	})
	cmdCancel = byID("cancel", "Cancelled task %s.", func(ctx context.Context, api *localapi.Client, id string) error {
		return api.Cancel(ctx, id)
	})
)

func cmdReject(ctx context.Context, e env, args []string) error {
	var reason string
	return remote(ctx, e, "reject", args, [2]int{1, 1}, func(c *cli) {
		c.StringVar(&reason, "reason", "", "why the result is not good enough (required)")
	}, func(ctx context.Context, c *cli, api *localapi.Client) (any, func(env), error) {
		if reason == "" {
			return nil, nil, usagef("--reason is required")
		}
		err := api.Reject(ctx, c.args[0], reason)
		return map[string]bool{"ok": err == nil}, say("Rejected task %s; it is open again.", c.args[0]), err
	})
}

func cmdReopen(ctx context.Context, e env, args []string) error {
	var body string
	return remote(ctx, e, "reopen", args, [2]int{1, 1}, func(c *cli) {
		c.StringVar(&body, "body", "", "replacement task text")
	}, func(ctx context.Context, c *cli, api *localapi.Client) (any, func(env), error) {
		var b *string
		c.Visit(func(f *flagT) {
			if f.Name == "body" {
				b = &body
			}
		})
		err := api.Reopen(ctx, c.args[0], b)
		return map[string]bool{"ok": err == nil}, say("Task %s is open again.", c.args[0]), err
	})
}

func cmdStale(ctx context.Context, e env, args []string) error {
	var adopt int64
	return remote(ctx, e, "stale", args, [2]int{0, 0}, func(c *cli) {
		c.Int64Var(&adopt, "adopt", 0, "make this stale result the task's submission (then accept or reject it)")
	}, func(ctx context.Context, _ *cli, api *localapi.Client) (any, func(env), error) {
		if adopt != 0 {
			err := api.Adopt(ctx, adopt)
			return map[string]bool{"ok": err == nil}, say("Adopted stale result %d; the task is submitted again.", adopt), err
		}
		rs, err := api.Stale(ctx, "")
		return rs, func(e env) { printStale(e, rs) }, err
	})
}

func cmdJobs(ctx context.Context, e env, args []string) error {
	return remote(ctx, e, "jobs", args, [2]int{0, 0}, nil, func(ctx context.Context, _ *cli, api *localapi.Client) (any, func(env), error) {
		js, err := api.Jobs(ctx)
		return js, func(e env) { printJobs(e, js) }, err
	})
}

func cmdReceipts(ctx context.Context, e env, args []string) error {
	return remote(ctx, e, "receipts", args, [2]int{0, 0}, nil, func(ctx context.Context, _ *cli, api *localapi.Client) (any, func(env), error) {
		rs, err := api.Receipts(ctx)
		return rs, func(e env) { printReceipts(e, rs) }, err
	})
}

// waitDefaultSeconds is how long imece wait waits when --timeout is not given.
const waitDefaultSeconds = 30 * 60

// waitPollSeconds is how long one ask of the node lasts. The parent is checked
// between asks, so a wait whose agent is gone ends before it takes a task.
const waitPollSeconds = 10

// cmdWait waits for work without an agent: it asks the node for a task again
// and again, and ends when the node has taken one or after --timeout. An agent
// runs it in a shell instead of calling imece_next in a loop, so the wait
// costs no tokens. The task stays with this node, so imece_next gives it at
// once. It never waits for ever, and it ends without taking a task when the
// process that started it is gone: a task taken with no agent to do it would
// stay held until its lease ends.
func cmdWait(ctx context.Context, e env, args []string) error {
	var tags string
	timeout := waitDefaultSeconds
	return remote(ctx, e, "wait", args, [2]int{0, 0},
		func(c *cli) {
			c.StringVar(&tags, "tags", "", "comma-separated tags you offer")
			c.IntVar(&timeout, "timeout", waitDefaultSeconds, "give up after this many seconds")
		},
		func(ctx context.Context, _ *cli, api *localapi.Client) (any, func(env), error) {
			if timeout <= 0 {
				return nil, nil, usagef("--timeout must be more than 0 seconds")
			}
			var list []string
			for _, t := range strings.Split(tags, ",") {
				if t = strings.TrimSpace(t); t != "" {
					list = append(list, t)
				}
			}
			parentGone, stop := watchParent(e.stderr)
			defer stop()
			deadline := time.Now().Add(time.Duration(timeout) * time.Second)
			for {
				if parentGone() {
					return nil, say("The process that started this wait has ended. No task was taken."), nil
				}
				left := int(time.Until(deadline).Seconds())
				if left <= 0 {
					return nil, say("No task came in %d seconds.", timeout), nil
				}
				job, err := api.Next(ctx, list, min(waitPollSeconds, left))
				if err != nil {
					return nil, nil, err
				}
				if job != nil {
					t := job.Grant.Task
					return job, say("This node took task %s, attempt %d (%q). Call imece_next to read it and do the work.", t.ID, job.Grant.Attempt, t.Title), nil
				}
			}
		})
}

func cmdMCP(ctx context.Context, e env, args []string) error {
	c := newCLI("mcp", e, false)
	if err := c.parse(args); err != nil {
		return err
	}
	dir, err := c.nodeDir()
	if err != nil {
		return err
	}
	// Start even when the node does not run yet: the client reads local.json
	// on every call, and a tool called while the node is down tells the agent
	// to start it.
	srv := mcp.New(localapi.NewClientAt(filepath.Join(dir, localapi.FileName)), version)
	srv.SetTextsDir(textsDir())
	// Tell the agent how to wait for work without calling imece_next in a
	// loop, and how to start the node.
	if bin, err := os.Executable(); err == nil {
		if dir, err = filepath.Abs(dir); err == nil {
			srv.SetWaitCommand(fmt.Sprintf("%q wait --dir %q", bin, dir))
			srv.SetStartCommand(fmt.Sprintf("%q node --dir %q", bin, dir))
			// The app's agent (agentrun) uses no installed command: a note
			// that they are out of date would only reach its result.
			if home, err := os.UserHomeDir(); err == nil && os.Getenv(agentrun.AppAgentEnv) == "" {
				srv.SetAgentFiles(agentFiles(home, bin, dir))
			}
		}
	}
	return srv.Serve(ctx, e.stdin, e.stdout)
}
