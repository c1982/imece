package localapi

import (
	"bufio"

	"errors"
	"imece/internal/gitx"
	"os"
	"regexp"
	"strings"
)

var commitRE = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// baseOf reads the base commit a code task's text ends with: the last
// non-empty line must be BaseLabel followed by a full commit hash. The text
// comes from another node, so anything else gives "".
func baseOf(body string) string {
	lines := strings.Split(strings.TrimRight(body, "\r\n \t"), "\n")
	last := strings.TrimRight(lines[len(lines)-1], "\r \t")
	if c, ok := strings.CutPrefix(last, BaseLabel); ok && commitRE.MatchString(c) {
		return c
	}
	return ""
}

// remoteOf reads the URL a code task's worker clones from: the line before
// the base line, RemoteLabel and a URL that passes gitx.CheckRemote.
func remoteOf(body string) string {
	if baseOf(body) == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(body, "\r\n \t"), "\n")
	if len(lines) < 2 {
		return ""
	}
	u, ok := strings.CutPrefix(strings.TrimRight(lines[len(lines)-2], "\r \t"), RemoteLabel)
	if !ok || gitx.CheckRemote(u) != nil {
		return ""
	}
	return u
}

// remoteTask is what the last lines of a remote code task's text name.
type remoteTask struct {
	URL, Base          string
	Branch, BaseBranch string
}

// remoteInfo reads the lines of a remote code task: the remote and base lines
// (see remoteOf), and above them, in any order, at most one BranchLabel and
// one BaseBranchLabel line, each with a name that passes gitx.CheckBranch. A
// line that does not pass is not taken.
func remoteInfo(body string) remoteTask {
	r := remoteTask{URL: remoteOf(body), Base: baseOf(body)}
	if r.URL == "" {
		return remoteTask{}
	}
	lines := strings.Split(strings.TrimRight(body, "\r\n \t"), "\n")
	for i := len(lines) - 3; i >= 0 && i >= len(lines)-4; i-- {
		line := strings.TrimRight(lines[i], "\r \t")
		if b, ok := strings.CutPrefix(line, BranchLabel); ok && r.Branch == "" && gitx.CheckBranch(b) == nil {
			r.Branch = b
		} else if b, ok := strings.CutPrefix(line, BaseBranchLabel); ok && r.BaseBranch == "" && gitx.CheckBranch(b) == nil {
			r.BaseBranch = b
		} else {
			break
		}
	}
	return r
}

// withRemote appends the lines of r to a task's text: the branch lines, the
// remote line and the base line.
func withRemote(body string, r remoteTask) string {
	body = strings.TrimRight(body, "\r\n \t")
	if body != "" {
		body += "\n\n"
	}
	if r.Branch != "" {
		body += BranchLabel + r.Branch + "\n"
	}
	if r.BaseBranch != "" {
		body += BaseBranchLabel + r.BaseBranch + "\n"
	}
	return body + RemoteLabel + r.URL + "\n" + BaseLabel + r.Base
}

// withBase appends the base line to a task's text.
func withBase(body, commit string) string {
	body = strings.TrimRight(body, "\r\n \t")
	if body == "" {
		return BaseLabel + commit
	}
	return body + "\n\n" + BaseLabel + commit
}

// keepBase gives a replacement text the base line (and the remote and branch
// lines) of the old one when the new text has none.
func keepBase(old, replacement string) string {
	c := baseOf(old)
	if c == "" || baseOf(replacement) != "" {
		return replacement
	}
	if r := remoteInfo(old); r.URL != "" {
		return withRemote(replacement, r)
	}
	return withBase(replacement, c)
}

// bundleHead reads the commit HEAD points at from the header of a bundle file.
func bundleHead(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for range 10000 {
		line, rerr := r.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break // the header ends at the first empty line
		}
		if line[0] != '#' && line[0] != '@' && line[0] != '-' {
			if oid, ref, ok := strings.Cut(line, " "); ok && ref == "HEAD" && commitRE.MatchString(oid) {
				return oid, nil
			}
		}
		if rerr != nil {
			break
		}
	}
	return "", errors.New("localapi: the bundle names no HEAD commit")
}
