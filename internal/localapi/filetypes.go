package localapi

import (
	"imece/internal/node"
	"imece/internal/queue"
)

// Names of the files that carry a repository, and the line that names a code
// task's base commit (see docs/protocol.md, "Blob transfer").
const (
	RepoBundle   = "repo.bundle"
	ResultBundle = "result.bundle"
	BaseLabel    = "imece-base: "
	RemoteLabel  = "imece-remote: "
	// BranchLabel names the branch of a remote repository that the worker
	// pushes to and pulls from; BaseBranchLabel the branch the base commit
	// comes from, which the worker may also pull. Both lines, when there,
	// stand just above the RemoteLabel line.
	BranchLabel     = "imece-branch: "
	BaseBranchLabel = "imece-base-branch: "
)

// FileArg is a local file given to the node by path. Name is the name it gets
// on the wire; empty means the file's base name.
type FileArg struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
}

// RepoArg is a repository a code task carries. Scope is "snapshot" (default),
// "full" or "files"; Base is the commit or ref to start from (default HEAD);
// Paths limits a snapshot to those paths, and for "files" names the files and
// directories of the work tree that are sent.
//
// With URL, or Remote and Dir, the repository does not travel: the worker's
// node clones it from that URL (Remote reads the URL of Dir's origin), at the
// base commit, shallow for "snapshot" and with history for "full". Branch,
// only with a remote, is the branch of the remote the worker pushes its
// commits to and pulls from.
type RepoArg struct {
	Dir    string   `json:"dir,omitempty"`
	URL    string   `json:"url,omitempty"`
	Remote bool     `json:"remote,omitempty"`
	Branch string   `json:"branch,omitempty"`
	Base   string   `json:"base,omitempty"`
	Scope  string   `json:"scope,omitempty"`
	Paths  []string `json:"paths,omitempty"`
}

// PostRequest is a task to post, optionally with local files and a repository
// that the node turns into inputs.
type PostRequest struct {
	queue.NewTask
	Files []FileArg `json:"files,omitempty"`
	Repo  *RepoArg  `json:"repo,omitempty"`
}

// WorkRepo is the worker's repository whose new commits are the result.
// Base defaults to the base named in the task's text.
type WorkRepo struct {
	Dir  string `json:"dir"`
	Base string `json:"base,omitempty"`
}

// SubmitRequest is the worker's result, optionally with local files and the
// repository to bundle; the node uploads them before it submits.
type SubmitRequest struct {
	node.Result
	Files []FileArg `json:"files,omitempty"`
	Repo  *WorkRepo `json:"repo,omitempty"`
}

// CommitRequest asks the node to commit the work tree of a job's clone.
type CommitRequest struct {
	Message string `json:"message"`
	// Tracked commits the changes to tracked files only; new files stay out
	// and the response names them in Left. With Tracked, a work tree with
	// nothing to commit is no error: the response has no Commit.
	Tracked bool `json:"tracked,omitempty"`
}

// CommitResponse is the commit made in a job's clone.
type CommitResponse struct {
	Commit string   `json:"commit"`
	Files  []string `json:"files"`
	Left   []string `json:"left,omitempty"`
}

// InputsResponse says where a job's inputs are. RepoDir and Base are set when
// the task carries a repository: RepoDir is a checked-out clone and Base the
// commit the result is measured from.
type InputsResponse struct {
	InputsDir string `json:"inputs_dir"`
	WorkDir   string `json:"work_dir"`
	RepoDir   string `json:"repo_dir,omitempty"`
	Base      string `json:"base,omitempty"`
	// For a remote repository: its URL (the clone's origin), the branch the
	// worker pushes to and pulls from, and the branch of the base commit.
	Remote     string `json:"remote,omitempty"`
	Branch     string `json:"branch,omitempty"`
	BaseBranch string `json:"base_branch,omitempty"`
}

// DirRequest names a local directory.
type DirRequest struct {
	Dir string `json:"dir"`
}

// ExportResponse lists the files an export wrote.
type ExportResponse struct {
	Files []string `json:"files"`
}

// FetchRequest names the owner's repository.
type FetchRequest struct {
	Repo string `json:"repo"`
}

// FetchResponse names the branch the result was fetched into. Replayed says
// that a snapshot's commits were rebuilt on the owner's commit (they then have
// new hashes; Original keeps them as they came); Note says why they could not be.
type FetchResponse struct {
	Ref      string `json:"ref"`
	Original string `json:"original,omitempty"`
	Replayed bool   `json:"replayed,omitempty"`
	Note     string `json:"note,omitempty"`
}
