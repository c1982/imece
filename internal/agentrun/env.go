package agentrun

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// agentEnv is the environment of the agent: this process's, with the PATH of
// the user's login shell. An app started from the Dock or Finder gets a short
// PATH (/usr/bin:/bin:...), without the tools a task needs (go, node, git
// from Homebrew); the login shell has the user's own. Variables that tell
// Claude Code it runs inside another Claude Code are left out.
func agentEnv() []string {
	env := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "CLAUDECODE" || k == "CLAUDE_CODE_ENTRYPOINT" {
			continue
		}
		env = append(env, kv)
	}
	if p := loginPath(); p != "" {
		env = setEnv(env, "PATH", p)
	}
	return env
}

func setEnv(env []string, key, value string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); k != key {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+value)
}

func getEnv(env []string, key string) string {
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			return v
		}
	}
	return ""
}

const pathMark = "__IMECE_PATH__"

// loginPath is the PATH of the user's interactive login shell; "" on Windows
// or when it cannot be read.
func loginPath() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sh, "-ilc", `printf '\n`+pathMark+`%s\n' "$PATH"`)
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if p, ok := strings.CutPrefix(sc.Text(), pathMark); ok && p != "" {
			return p
		}
	}
	return ""
}

// findClaude gives the claude command to run: the one given, else the first
// on the PATH of env, else one in a usual install folder.
func findClaude(given string, env []string) (string, error) {
	if given != "" {
		if strings.ContainsAny(given, `/\`) {
			if isExec(given) {
				return given, nil
			}
			return "", errors.New("Claude Code is not at " + given)
		}
		if p := lookIn(given, getEnv(env, "PATH")); p != "" {
			return p, nil
		}
		return "", errors.New("Claude Code (" + given + ") is not on the PATH")
	}
	if p := lookIn("claude", getEnv(env, "PATH")); p != "" {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, p := range []string{
			filepath.Join(home, ".claude", "local", "claude"),
			filepath.Join(home, ".local", "bin", "claude"),
			"/opt/homebrew/bin/claude",
			"/usr/local/bin/claude",
		} {
			if isExec(p) {
				return p, nil
			}
		}
	}
	return "", errors.New("Claude Code (claude) is not installed, or not on the PATH; install it, or give the path of the claude command")
}

// lookIn finds name in the folders of path.
func lookIn(name, path string) string {
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat", ""}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		for _, ext := range exts {
			if p := filepath.Join(dir, name+ext); isExec(p) {
				return p
			}
		}
	}
	return ""
}

func isExec(p string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	return runtime.GOOS == "windows" || st.Mode()&0o111 != 0
}
