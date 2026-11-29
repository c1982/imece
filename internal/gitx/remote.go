package gitx

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RemoteProtocols are the transports a remote repository may use. A local
// path or file:// would read the worker's own repositories and ext:: runs a
// command, so neither is allowed; tests add "file" for a local remote.
var RemoteProtocols = []string{"https", "ssh"}

// scpLike is git's [user@]host:path form of an ssh URL. A one-letter host
// would be a Windows drive.
var scpLike = regexp.MustCompile(`^(?:[A-Za-z0-9._-]+@)?[A-Za-z0-9.-]{2,}:\S+$`)

// CheckRemote reports whether rawURL may name a remote repository: one of
// RemoteProtocols, with no password in it (a card is read by every member).
func CheckRemote(rawURL string) error {
	if rawURL == "" || strings.HasPrefix(rawURL, "-") || strings.ContainsAny(rawURL, " \t\r\n\x00") {
		return fmt.Errorf("gitx: bad repository URL %q", rawURL)
	}
	allowed := func(p string) bool {
		for _, x := range RemoteProtocols {
			if x == p {
				return true
			}
		}
		return false
	}
	if strings.Contains(rawURL, "::") {
		return fmt.Errorf("gitx: the repository URL %q uses a remote helper; use one of %s", rawURL, strings.Join(RemoteProtocols, ", "))
	}
	if u, err := url.Parse(rawURL); err == nil && u.Scheme != "" && strings.Contains(rawURL, "://") {
		scheme := strings.ToLower(u.Scheme)
		if scheme == "git+ssh" || scheme == "ssh+git" {
			scheme = "ssh"
		}
		if !allowed(scheme) {
			return fmt.Errorf("gitx: the repository URL %q uses %s; use one of %s", rawURL, scheme, strings.Join(RemoteProtocols, ", "))
		}
		if _, has := u.User.Password(); has {
			return errors.New("gitx: the repository URL holds a password; members read the task, so give the URL without it")
		}
		if scheme != "file" && u.Host == "" {
			return fmt.Errorf("gitx: the repository URL %q names no host", rawURL)
		}
		return nil
	}
	if scpLike.MatchString(rawURL) && allowed("ssh") {
		return nil
	}
	return fmt.Errorf("gitx: %q is not a repository URL (use https://… or ssh://…)", rawURL)
}

// remoteCmd runs git against a remote another member named: only the allowed
// transports, no hooks, no prompt (ssh in batch mode unless the user chose
// an ssh command), and cancelled with ctx. The user's own git configuration,
// credentials and keys are used.
func remoteCmd(ctx context.Context, dir string) cmd {
	env := []string{"GIT_PROTOCOL_FROM_USER=0"}
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		if v, _ := (cmd{}).line("config", "--get", "core.sshCommand"); v == "" {
			env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		}
	}
	return cmd{dir: dir, env: env, ctx: ctx}
}

func remoteArgs(args ...string) []string {
	pre := []string{"-c", "protocol.allow=never", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false",
		"-c", "submodule.recurse=false", "-c", "fetch.recurseSubmodules=false"}
	for _, p := range RemoteProtocols {
		pre = append(pre, "-c", "protocol."+p+".allow=always")
	}
	return append(pre, args...)
}

// ResolveRemote returns the commit ref names in the remote repository (a
// full hash is returned as it is).
func ResolveRemote(ctx context.Context, rawURL, ref string) (string, error) {
	if err := CheckRemote(rawURL); err != nil {
		return "", err
	}
	if isHash(ref) {
		return ref, nil
	}
	if ref == "" {
		ref = "HEAD"
	}
	if strings.HasPrefix(ref, "-") {
		return "", fmt.Errorf("gitx: bad ref %q", ref)
	}
	out, err := remoteCmd(ctx, "").line(remoteArgs("ls-remote", "--", rawURL, ref, ref+"^{}")...)
	if err != nil {
		return "", err
	}
	// An annotated tag is listed twice: the tag, then the commit (^{}).
	found := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if oid, name, ok := strings.Cut(line, "\t"); ok && isHash(oid) {
			found[name] = oid
		}
	}
	for _, name := range []string{ref, "refs/heads/" + ref, "refs/tags/" + ref + "^{}", "refs/tags/" + ref, ref + "^{}"} {
		if oid, ok := found[name+"^{}"]; ok && !strings.HasSuffix(name, "^{}") {
			return oid, nil
		}
		if oid, ok := found[name]; ok {
			return oid, nil
		}
	}
	return "", fmt.Errorf("gitx: %s has no ref %q", rawURL, ref)
}

// CloneRemote fetches commit from the remote repository into destDir, which
// must not exist, with the work tree checked out on branch main. shallow
// fetches the commit without its history. A clone that fails or is
// cancelled leaves nothing at destDir.
func CloneRemote(ctx context.Context, rawURL, commit string, shallow bool, destDir string) error {
	if err := CheckRemote(rawURL); err != nil {
		return err
	}
	if !isHash(commit) {
		return fmt.Errorf("gitx: bad commit %q", commit)
	}
	tmp, err := os.MkdirTemp(filepath.Dir(destDir), ".clone-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	local := cmd{dir: tmp}
	if _, err := local.git("init", "--quiet", "--initial-branch="+Branch, "."); err != nil {
		return err
	}
	fetch := []string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head"}
	if shallow {
		fetch = append(fetch, "--depth=1")
	}
	fetch = append(fetch, "--", rawURL, "+"+commit+":refs/imece/base")
	if _, err := remoteCmd(ctx, tmp).git(remoteArgs(fetch...)...); err != nil {
		return err
	}
	if _, err := local.git(remoteArgs("checkout", "--quiet", "-B", Branch, commit)...); err != nil {
		return err
	}
	if head, err := local.line("rev-parse", "HEAD"); err != nil || head != commit {
		return fmt.Errorf("gitx: the clone is at %q, not %s", head, commit)
	}
	return os.Rename(tmp, destDir)
}

// FetchRemoteCommit makes sure commit is in the repository at repoDir,
// fetching it from the remote under refs/imece/base/<taskID> if it is not.
func FetchRemoteCommit(ctx context.Context, repoDir, rawURL, commit, taskID string) error {
	if _, err := commitOf(repoDir, commit); err == nil {
		return nil
	}
	if err := CheckRemote(rawURL); err != nil {
		return err
	}
	ref := "refs/imece/base/" + taskID
	if _, err := (cmd{dir: repoDir}).git("check-ref-format", ref); err != nil {
		return fmt.Errorf("gitx: task ID %q is not usable in a ref name", taskID)
	}
	_, err := remoteCmd(ctx, repoDir).git(remoteArgs("fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--", rawURL, "+"+commit+":"+ref)...)
	return err
}

// OnRemote reports whether commit is on a remote-tracking branch of repoDir,
// that is, whether a worker can fetch it from the remote.
func OnRemote(repoDir, commit string) bool {
	out, err := (cmd{dir: repoDir}).line("branch", "--remotes", "--contains", commit)
	return err == nil && out != ""
}

// RemoteURL is the URL of the repository's remote: origin, or the only one.
func RemoteURL(repoDir string) (string, error) {
	c := cmd{dir: repoDir}
	if u, err := c.line("config", "--get", "remote.origin.url"); err == nil && u != "" {
		return u, nil
	}
	names, _ := c.line("remote")
	if list := strings.Fields(names); len(list) == 1 {
		return c.line("config", "--get", "remote."+list[0]+".url")
	}
	return "", errors.New("gitx: the repository has no origin remote: pass the URL")
}

// Head resolves ref (default HEAD) to a commit hash in repoDir.
func Head(repoDir, ref string) (string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	return commitOf(repoDir, ref)
}
