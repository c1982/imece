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

// withRemote appends the remote and base lines to a task's text.
func withRemote(body, url, commit string) string {
	body = strings.TrimRight(body, "\r\n \t")
	if body != "" {
		body += "\n\n"
	}
	return body + RemoteLabel + url + "\n" + BaseLabel + commit
}

// withBase appends the base line to a task's text.
func withBase(body, commit string) string {
	body = strings.TrimRight(body, "\r\n \t")
	if body == "" {
		return BaseLabel + commit
	}
	return body + "\n\n" + BaseLabel + commit
}

// keepBase gives a replacement text the base line (and the remote line) of
// the old one when the new text has none.
func keepBase(old, replacement string) string {
	c := baseOf(old)
	if c == "" || baseOf(replacement) != "" {
		return replacement
	}
	if u := remoteOf(old); u != "" {
		return withRemote(replacement, u, c)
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
