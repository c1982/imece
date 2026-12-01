package mcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"imece/internal/identity"
	"imece/internal/localapi"
	"imece/internal/node"
	"imece/internal/proto"
)

type nextArgs struct {
	WaitSeconds int      `json:"wait_seconds"`
	Tags        []string `json:"tags"`
	FetchInputs *bool    `json:"fetch_inputs"` // default true
}

func (s *Server) next(ctx context.Context, a nextArgs) (string, error) {
	job, err := s.api.Next(ctx, a.Tags, a.WaitSeconds)
	if err != nil {
		return "", err
	}
	stale := s.staleLine()
	if stale != "" {
		stale += "\n\n"
	}
	if job == nil {
		return stale + s.idleText(a), nil
	}
	text := stale + renderJob(*job, s.names(ctx), true)
	// Every task gets its work directory, also one with no inputs: without
	// it an agent writes its scratch files where its session runs, which is
	// often its user's own project.
	if a.FetchInputs == nil || *a.FetchInputs {
		in, err := s.api.Inputs(ctx, job.Owner, job.Grant.Task.ID)
		text += "\n" + renderInputs(in, err, len(job.Grant.Task.Inputs), false)
	}
	return text, nil
}

type heldArgs struct {
	OwnerKey string `json:"owner_key"`
	TaskID   string `json:"task_id"`
}

func (a heldArgs) owner() identity.PublicKey { return identity.PublicKey(a.OwnerKey) }

type heartbeatArgs struct {
	heldArgs
	Note string `json:"note"`
}

func (s *Server) heartbeat(ctx context.Context, a heartbeatArgs) (string, error) {
	lease, err := s.api.Heartbeat(ctx, a.owner(), a.TaskID, a.Note)
	if err != nil {
		return "", err
	}
	return "Lease renewed until " + when(lease) + ".", nil
}

type commitArgs struct {
	heldArgs
	Message string `json:"message"`
}

func (s *Server) commit(ctx context.Context, a commitArgs) (string, error) {
	c, err := s.api.Commit(ctx, a.owner(), a.TaskID, a.Message)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Committed %s in the task's repository: %d file(s): %s. imece_submit with repo {dir: <the clone>} sends the commits since the base.",
		c.Commit[:min(len(c.Commit), 12)], len(c.Files), strings.Join(c.Files, ", ")), nil
}

type submitArgs struct {
	heldArgs
	Summary       string             `json:"summary"`
	Outputs       []proto.BlobRef    `json:"outputs"`
	Files         []outFile          `json:"files"`
	Repo          *localapi.WorkRepo `json:"repo"`
	EffortSeconds int64              `json:"effort_seconds"`
	EffortTokens  int64              `json:"effort_tokens"`
}

// outFile is an output file of imece_submit: a local file by path, or its
// text in content, so that an agent need not write a file first (a host can
// refuse a subagent the writing of a report file).
type outFile struct {
	Path    string  `json:"path"`
	Name    string  `json:"name"`
	Content *string `json:"content"`
}

// localFiles turns output files into files by path: each content goes into a
// new file in a temporary directory, which the caller removes after the node
// has read it.
func localFiles(files []outFile) (out []localapi.FileArg, cleanup func(), err error) {
	cleanup = func() {}
	var tmp string
	for _, f := range files {
		switch {
		case f.Content == nil:
			if f.Path == "" {
				return nil, cleanup, fmt.Errorf("a file needs path or content")
			}
			out = append(out, localapi.FileArg{Path: f.Path, Name: f.Name})
			continue
		case f.Path != "":
			return nil, cleanup, fmt.Errorf("file %q: give path or content, not both", f.Path)
		case f.Name == "":
			return nil, cleanup, fmt.Errorf("a file given by content needs a name")
		}
		if tmp == "" {
			if tmp, err = os.MkdirTemp("", "imece-submit-"); err != nil {
				return nil, cleanup, err
			}
			dir := tmp
			cleanup = func() { _ = os.RemoveAll(dir) }
		}
		p := filepath.Join(tmp, fmt.Sprintf("%d", len(out)))
		if err := os.WriteFile(p, []byte(*f.Content), 0o600); err != nil {
			cleanup()
			return nil, func() {}, err
		}
		out = append(out, localapi.FileArg{Path: p, Name: f.Name})
	}
	return out, cleanup, nil
}

func (s *Server) submit(ctx context.Context, a submitArgs) (string, error) {
	files, cleanup, err := localFiles(a.Files)
	if err != nil {
		return "", err
	}
	defer cleanup()
	job, err := s.api.SubmitWith(ctx, a.owner(), a.TaskID, localapi.SubmitRequest{
		Result: node.Result{
			Summary: a.Summary, Outputs: a.Outputs,
			Effort: proto.Effort{Seconds: a.EffortSeconds, Tokens: a.EffortTokens},
		},
		Files: files, Repo: a.Repo,
	})
	if err != nil {
		return "", err
	}
	switch job.Status {
	case node.JobOutbox:
		return "Result signed and stored; the owner could not be reached, so it will be delivered when it is back.", nil
	case node.JobAccepted:
		return "Result delivered and already accepted.", nil
	}
	return "Result delivered (" + job.Status + "). The owner now decides whether to accept it.", nil
}

type blockArgs struct {
	heldArgs
	Question string `json:"question"`
}

func (s *Server) block(ctx context.Context, a blockArgs) (string, error) {
	if err := s.api.Block(ctx, a.owner(), a.TaskID, a.Question); err != nil {
		return "", err
	}
	return "Task handed back with your question. The owner will correct it and reopen it.", nil
}

type releaseArgs struct {
	heldArgs
	Reason string `json:"reason"`
}

func (s *Server) release(ctx context.Context, a releaseArgs) (string, error) {
	if err := s.api.Release(ctx, a.owner(), a.TaskID, a.Reason); err != nil {
		return "", err
	}
	return "Task released. The owner and the next worker see your reason. This node does not get the task again until the owner changes it.", nil
}

type subtaskArgs struct {
	heldArgs
	postArgs
}

func (s *Server) subtask(ctx context.Context, a subtaskArgs) (string, error) {
	t, err := s.api.Subtask(ctx, a.owner(), a.TaskID, a.postArgs.task())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Posted subtask %s (depth %d) in your own queue. Accept its result with imece_accept, then submit the parent yourself.", t.ID, t.Depth), nil
}

// idleText answers imece_next when no task is open. Each call of imece_next
// is a model turn, so the agent is sent to a shell wait that costs no tokens.
func (s *Server) idleText(a nextArgs) string {
	if s.waitCmd == "" {
		return fmt.Sprintf("No task is available right now (waited up to %d s). Call imece_next again.", a.WaitSeconds)
	}
	cmd := s.waitCmd
	if len(a.Tags) > 0 {
		cmd += " --tags " + strings.Join(a.Tags, ",")
	}
	return strings.NewReplacer("{{SECONDS}}", strconv.Itoa(a.WaitSeconds), "{{WAIT}}", cmd).Replace(s.texts.text("idle-wait"))
}
