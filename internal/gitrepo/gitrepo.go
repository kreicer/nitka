// Package gitrepo wraps the system git binary for a bare repository.
// It never uses a worktree or the shared index: commits are built with a
// temporary index file, commit-tree and a compare-and-swap update-ref.
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const Branch = "refs/heads/main"

// ErrRefMoved means the branch was moved by someone else between reading it and
// updating it. The caller should rebase its change on the new head and retry.
var ErrRefMoved = errors.New("gitrepo: branch moved concurrently")

type Repo struct {
	Dir string
}

type Identity struct {
	Name  string
	Email string
}

// Change is one file operation in a commit. Empty Content with Delete set
// removes the path.
type Change struct {
	Path    string
	Content []byte
	Delete  bool
}

type FileStatus struct {
	Status byte // 'A', 'M', 'D'
	Path   string
}

func Init(ctx context.Context, dir string) (*Repo, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	r := &Repo{Dir: dir}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return r, nil
	}
	if _, err := r.run(ctx, nil, nil, "init", "--bare", "--initial-branch=main", "."); err != nil {
		return nil, err
	}
	return r, nil
}

// HasCommit reports whether commit exists in the repository.
func (r *Repo) HasCommit(ctx context.Context, commit string) (bool, error) {
	_, code, err := r.runCode(ctx, nil, nil, "cat-file", "-e", commit+"^{commit}")
	if code == 1 || code == 128 {
		return false, nil
	}
	return err == nil, err
}

// Open returns the repository at dir. Dir is made absolute because git runs
// with both its working directory and GIT_DIR set to it.
func Open(dir string) *Repo {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return &Repo{Dir: dir}
}

func (r *Repo) run(ctx context.Context, env []string, stdin []byte, args ...string) ([]byte, error) {
	out, _, err := r.runCode(ctx, env, stdin, args...)
	return out, err
}

func (r *Repo) runCode(ctx context.Context, env []string, stdin []byte, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), "GIT_DIR="+r.Dir, "LC_ALL=C")
	cmd.Env = append(cmd.Env, env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		return stdout.Bytes(), code, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), 0, nil
}

// Head returns the commit of the main branch, or "" if the repository is empty.
func (r *Repo) Head(ctx context.Context) (string, error) {
	out, code, err := r.runCode(ctx, nil, nil, "rev-parse", "--verify", "--quiet", Branch)
	if code == 1 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Files lists all blob paths in the tree of commit.
func (r *Repo) Files(ctx context.Context, commit string) ([]string, error) {
	if commit == "" {
		return nil, nil
	}
	out, err := r.run(ctx, nil, nil, "ls-tree", "-r", "-z", "--name-only", commit)
	if err != nil {
		return nil, err
	}
	return splitZ(out), nil
}

// ReadFile returns the content of path at commit and false if it does not exist.
func (r *Repo) ReadFile(ctx context.Context, commit, path string) ([]byte, bool, error) {
	out, code, err := r.runCode(ctx, nil, nil, "cat-file", "blob", commit+":"+path)
	if code == 128 {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// Diff lists files changed between two commits. An empty from means the empty tree.
func (r *Repo) Diff(ctx context.Context, from, to string) ([]FileStatus, error) {
	if from == "" {
		paths, err := r.Files(ctx, to)
		if err != nil {
			return nil, err
		}
		res := make([]FileStatus, len(paths))
		for i, p := range paths {
			res[i] = FileStatus{Status: 'A', Path: p}
		}
		return res, nil
	}
	out, err := r.run(ctx, nil, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-status", from, to)
	if err != nil {
		return nil, err
	}
	parts := splitZ(out)
	var res []FileStatus
	for i := 0; i+1 < len(parts); i += 2 {
		res = append(res, FileStatus{Status: parts[i][0], Path: parts[i+1]})
	}
	return res, nil
}

// GrepFiles returns paths at commit whose content contains the literal s.
func (r *Repo) GrepFiles(ctx context.Context, commit, s string) ([]string, error) {
	out, code, err := r.runCode(ctx, nil, nil, "grep", "-l", "-z", "-F", "-e", s, commit, "--", "*.md")
	if code == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range splitZ(out) {
		paths = append(paths, strings.TrimPrefix(p, commit+":"))
	}
	return paths, nil
}

// WriteBlob stores content as a blob and returns its id.
func (r *Repo) WriteBlob(ctx context.Context, content []byte) (string, error) {
	out, err := r.run(ctx, nil, content, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// MergeFile does a three-way merge of blob contents. conflicts is the number of
// conflicting hunks; the merged text then contains conflict markers.
func (r *Repo) MergeFile(ctx context.Context, ours, base, theirs []byte) (merged []byte, conflicts int, err error) {
	ids := make([]string, 3)
	for i, c := range [][]byte{ours, base, theirs} {
		if ids[i], err = r.WriteBlob(ctx, c); err != nil {
			return nil, 0, err
		}
	}
	out, code, err := r.runCode(ctx, nil, nil, "merge-file", "-p", "--object-id", ids[0], ids[1], ids[2])
	if err != nil && code <= 0 {
		return nil, 0, err
	}
	return out, code, nil
}

// Commit applies changes on top of parent and moves the branch from parent to
// the new commit. It returns ErrRefMoved if the branch is no longer at parent.
func (r *Repo) Commit(ctx context.Context, parent string, changes []Change, who Identity, msg string) (string, error) {
	idx, err := os.CreateTemp("", "nitka-index-*")
	if err != nil {
		return "", err
	}
	idx.Close()
	os.Remove(idx.Name())
	defer os.Remove(idx.Name())
	env := []string{"GIT_INDEX_FILE=" + idx.Name()}

	if parent != "" {
		if _, err := r.run(ctx, env, nil, "read-tree", parent); err != nil {
			return "", err
		}
	}
	var info bytes.Buffer
	for _, c := range changes {
		if c.Delete {
			fmt.Fprintf(&info, "0 %s\t%s\x00", strings.Repeat("0", 40), c.Path)
			continue
		}
		blob, err := r.WriteBlob(ctx, c.Content)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&info, "100644 %s\t%s\x00", blob, c.Path)
	}
	if _, err := r.run(ctx, env, info.Bytes(), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	out, err := r.run(ctx, env, nil, "write-tree")
	if err != nil {
		return "", err
	}
	tree := strings.TrimSpace(string(out))

	args := []string{"commit-tree", tree, "-m", msg}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	idEnv := []string{
		"GIT_AUTHOR_NAME=" + who.Name, "GIT_AUTHOR_EMAIL=" + who.Email,
		"GIT_COMMITTER_NAME=" + who.Name, "GIT_COMMITTER_EMAIL=" + who.Email,
	}
	out, err = r.run(ctx, idEnv, nil, args...)
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(string(out))

	old := parent
	if old == "" {
		old = strings.Repeat("0", len(commit))
	}
	if _, err := r.run(ctx, nil, nil, "update-ref", Branch, commit, old); err != nil {
		if head, herr := r.Head(ctx); herr == nil && head != parent {
			return "", ErrRefMoved
		}
		return "", err
	}
	return commit, nil
}

// Subject returns the first line of a commit message.
func (r *Repo) Subject(ctx context.Context, commit string) (string, error) {
	out, err := r.run(ctx, nil, nil, "log", "-1", "--format=%s", commit)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Log returns commit subjects from newest to oldest as "<hash> <subject>".
func (r *Repo) Log(ctx context.Context, commit string) ([]string, error) {
	if commit == "" {
		return nil, nil
	}
	out, err := r.run(ctx, nil, nil, "log", "--format=%H %s", commit)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n"), nil
}

type LogEntry struct {
	Hash    string
	Author  string
	Time    int64
	Subject string
	// Agent is the Nitka-Agent trailer: the edit came from an AI agent.
	Agent string
}

// PathLog lists commits that changed path, following renames.
func (r *Repo) PathLog(ctx context.Context, commit, path string) ([]LogEntry, error) {
	out, err := r.run(ctx, nil, nil, "log", "--follow", "-z", "--format=%H%x1f%an%x1f%at%x1f%s%x1f%(trailers:key=Nitka-Agent,valueonly,separator=%x2C)", commit, "--", path)
	if err != nil {
		return nil, err
	}
	var res []LogEntry
	for _, rec := range splitZ(out) {
		f := strings.Split(strings.TrimSpace(rec), "\x1f")
		if len(f) != 5 {
			continue
		}
		var t int64
		fmt.Sscan(f[2], &t)
		res = append(res, LogEntry{Hash: f[0], Author: f[1], Time: t, Subject: f[3], Agent: strings.TrimSpace(f[4])})
	}
	return res, nil
}

// Parent returns the first parent of commit, or "" for a root commit.
func (r *Repo) Parent(ctx context.Context, commit string) (string, error) {
	out, code, err := r.runCode(ctx, nil, nil, "rev-parse", "--verify", "--quiet", commit+"^")
	if code == 1 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Bundle writes every ref and the objects they need to one file. It fails on
// an empty repository.
func (r *Repo) Bundle(ctx context.Context, path string) error {
	_, err := r.run(ctx, nil, nil, "bundle", "create", path, "--all")
	return err
}

// FetchBundle takes every ref of a bundle as it is.
func (r *Repo) FetchBundle(ctx context.Context, path string) error {
	if _, err := r.run(ctx, nil, nil, "bundle", "verify", "--quiet", path); err != nil {
		return err
	}
	_, err := r.run(ctx, nil, nil, "fetch", "--quiet", path, "+refs/*:refs/*")
	return err
}

func splitZ(b []byte) []string {
	s := strings.TrimSuffix(string(b), "\x00")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}
