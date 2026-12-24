package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const (
	gitFetchTimeout = 120 * time.Second
	// queuePushTimeout covers the pre-push hook, which runs the repository's local build inside the push.
	queuePushTimeout = 30 * time.Minute
	// hookOutputWait is how long a push waits for output of a process that its hook left running.
	hookOutputWait = time.Second
)

func withoutGitEnv(env []string) []string           { return core.WithoutGitEnv(env, false) }
func withoutGitEnvKeepConfig(env []string) []string { return core.WithoutGitEnv(env, true) }
func setEnvVar(env []string, key, val string) []string {
	return core.SetEnvVar(env, key, val)
}

func gitRun(timeout time.Duration, dir string, args ...string) (cmdResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	full := make([]string, 0, len(args)+2)
	if dir != "" {
		full = append(full, "-C", dir)
	}
	full = append(full, args...)
	return runExec(ctx, "", withoutGitEnv(os.Environ()), nil, "git", full...)
}

func gitPushQueueRef(ctx context.Context, root, ref string) (output string, err error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "push", "--quiet", "origin", "HEAD:refs/heads/"+ref) //nolint:gosec // G204: fixed binary, ref is the queue prefix and a sha
	cmd.Env = withoutGitEnv(os.Environ())
	cmd.WaitDelay = hookOutputWait
	out := &tailBuffer{limit: maxStderrBytes}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Run()
	switch {
	case errors.Is(err, exec.ErrWaitDelay):
		err = nil
	case err != nil && ctx.Err() != nil:
		err = ctx.Err()
	}
	return out.String(), err
}

func gitRepoRoot(dir string) (string, error) {
	res, err := gitRun(defaultCmdTimeout, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("git rev-parse --show-toplevel: %w", err)
	}
	return strings.TrimSpace(string(res.stdout)), nil
}

func gitRevParse(root, rev string) (string, error) {
	res, err := gitRun(defaultCmdTimeout, root, "rev-parse", "--verify", "--quiet", rev)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(res.stdout)), nil
}

func gitRevListReverse(root string, revArgs []string) ([]string, error) {
	if len(revArgs) == 0 {
		return nil, errors.New("rev-list arguments are required")
	}
	args := make([]string, 0, len(revArgs)+2)
	args = append(args, "rev-list", "--reverse")
	args = append(args, revArgs...)
	// gitRun returns a cmdResult value struct, never a nil pointer; stderr is safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	res, err := gitRun(defaultCmdTimeout, root, args...)
	if err != nil {
		return nil, fmt.Errorf("git rev-list: %s", strings.TrimSpace(string(res.stderr)))
	}
	return core.ParseNonEmptyLines(string(res.stdout)), nil
}

func gitCommitMeta(root, sha string) (parents []string, authorEmail, subject, body string, err error) {
	res, err := gitRun(defaultCmdTimeout, root, "show", "-s", "--format=%P%x00%ae%x00%s%x00%B", sha, "--")
	if err != nil {
		return nil, "", "", "", fmt.Errorf("git show %s: %w", sha, err)
	}
	parents, authorEmail, subject, body, err = core.ParseGitCommitMeta(res.stdout)
	if err != nil {
		return nil, "", "", "", fmt.Errorf("git show %s: %w", sha, err)
	}
	return parents, authorEmail, subject, body, nil
}

func gitCommitNumstat(root, sha string) ([]core.NumstatEntry, error) {
	res, err := gitRun(defaultCmdTimeout, root, "show", "--numstat", "--no-renames", "--format=", "-z", sha, "--")
	if err != nil {
		return nil, fmt.Errorf("git numstat %s: %w", sha, err)
	}
	return core.ParseGitNumstatZ(res.stdout), nil
}

func gitCommitChangedFiles(root, sha string) (all, deleted []string, err error) {
	res, err := gitRun(defaultCmdTimeout, root, "diff-tree", "--no-commit-id", "--no-renames", "--root", "-r", "--name-status", "-z", sha)
	if err != nil {
		return nil, nil, fmt.Errorf("git diff-tree %s: %w", sha, err)
	}
	all, deleted = core.ParseGitChangedFilesZ(res.stdout)
	return all, deleted, nil
}

func gitCommitAddedLines(root, sha string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	args := make([]string, 0, len(paths)+6)
	args = append(args, "show", "--format=", "--unified=0", "--no-renames", sha, "--")
	args = append(args, paths...)
	res, err := gitRun(defaultCmdTimeout, root, args...)
	if err != nil {
		return nil, fmt.Errorf("git show diff %s: %w", sha, err)
	}
	return core.ParseAddedDiffLines(string(res.stdout)), nil
}

func gitDiffNamesZ(root, revRange string) ([]string, error) {
	res, err := gitRun(defaultCmdTimeout, root, "diff", "--no-renames", "--name-only", "-z", revRange, "--")
	if err != nil {
		return nil, fmt.Errorf("git diff %s: %w", revRange, err)
	}
	return core.ParseNULStrings(res.stdout), nil
}

func gitShowFile(root, rev, relPath string) ([]byte, bool, error) {
	spec := rev + ":" + relPath
	// gitRun returns a cmdResult value struct, never a nil pointer; exitCode is safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	res, err := gitRun(defaultCmdTimeout, root, "cat-file", "-e", spec)
	if err != nil {
		if res.exitCode == 128 {
			return nil, false, nil
		}
		if res.exitCode == 1 {
			return nil, false, nil
		}
		return nil, false, err
	}
	res, err = gitRun(defaultCmdTimeout, root, "show", spec)
	if err != nil {
		return nil, false, err
	}
	return res.stdout, true, nil
}

// gitGenuineRevert reports whether sha only undoes targets, which are earlier
// commits of its own history. An error means that git could not check it, which
// says nothing about the commit.
func gitGenuineRevert(root, sha string, targets []string) (bool, error) {
	if len(targets) == 0 {
		return false, nil
	}
	parent, err := gitRevParse(root, sha+"^")
	if err != nil {
		return false, nil //nolint:nilerr // a root commit has no parent and undoes nothing
	}
	wantTree, err := gitRevParse(root, sha+"^{tree}")
	if err != nil {
		return false, fmt.Errorf("git rev-parse %s^{tree}: %w", sha, err)
	}
	earlier := make([]string, 0, len(targets))
	for _, target := range targets {
		full, err := gitRevParse(root, target+"^{commit}")
		if err != nil {
			return false, nil //nolint:nilerr // the target is unknown or ambiguous
		}
		if ok, err := gitCheckAncestor(root, full, parent); err != nil || !ok {
			return false, err
		}
		earlier = append(earlier, full)
	}
	tmp, err := os.MkdirTemp("", "tbd-revert-*")
	if err != nil {
		return false, err
	}
	defer func() {
		_, _ = gitRun(defaultCmdTimeout, root, "worktree", "remove", "--force", tmp)
		_ = os.RemoveAll(tmp)
	}()
	if _, err := gitRun(defaultCmdTimeout, root, "worktree", "add", "--detach", "--quiet", tmp, parent); err != nil {
		return false, fmt.Errorf("git worktree add: %w", err)
	}
	for _, target := range earlier {
		if _, err := gitRun(defaultCmdTimeout, tmp, "revert", "--no-commit", target); err != nil {
			return false, nil //nolint:nilerr // the target does not revert cleanly
		}
	}
	res, err := gitRun(defaultCmdTimeout, tmp, "write-tree")
	if err != nil {
		return false, fmt.Errorf("git write-tree: %w", err)
	}
	return strings.TrimSpace(string(res.stdout)) == wantTree, nil
}

func gitFetchBranch(root, remote, branch string) (string, error) {
	if _, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", remote, branch); err != nil {
		return "", fmt.Errorf("git fetch %s %s failed", remote, branch)
	}
	return gitRevParse(root, "FETCH_HEAD")
}

func gitIsAncestor(root, ancestor, descendant string) bool {
	ok, err := gitCheckAncestor(root, ancestor, descendant)
	return err == nil && ok
}

// gitCheckAncestor tells "not an ancestor" from a git failure.
func gitCheckAncestor(root, ancestor, descendant string) (bool, error) {
	// gitRun returns a cmdResult value struct, never a nil pointer; exitCode is safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	if res, err := gitRun(defaultCmdTimeout, root, "merge-base", "--is-ancestor", ancestor, descendant); err != nil {
		if res.exitCode == 1 {
			return false, nil
		}
		return false, fmt.Errorf("git merge-base: %w", err)
	}
	return true, nil
}

func gitIsClean(root string) (bool, error) {
	// gitRun returns a cmdResult value struct, never a nil pointer; exitCode is safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	if res, err := gitRun(defaultCmdTimeout, root, "diff", "--quiet"); err != nil {
		if res.exitCode == 1 {
			return false, nil
		}
		return false, err
	}
	// gitRun returns a cmdResult value struct, never a nil pointer; exitCode is safe to read on error
	// nosemgrep: trailofbits.go.invalid-usage-of-modified-variable.invalid-usage-of-modified-variable
	if res, err := gitRun(defaultCmdTimeout, root, "diff", "--cached", "--quiet"); err != nil {
		if res.exitCode == 1 {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func gitRemoteURL(root, remote string) (string, error) {
	res, err := gitRun(defaultCmdTimeout, root, "remote", "get-url", remote)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(res.stdout)), nil
}

func gitCommitTimestamp(root, sha string) (int64, error) {
	res, err := gitRun(defaultCmdTimeout, root, "show", "-s", "--format=%ct", sha, "--")
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(res.stdout)), 10, 64)
}

func lookupRemoteOnlyBranch(dir, name string, env []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitLookupTimeout)
	defer cancel()
	if _, err := runExec(ctx, "", env, nil, "git", "-C", dir, "rev-parse", "--verify", "--quiet", name); err == nil {
		return ""
	}
	res, err := runExec(ctx, "", env, nil, "git", "-C", dir, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/remotes/")
	if err != nil {
		return ""
	}
	return core.FindRemoteOnlyBranch(string(res.stdout), name)
}

// gitFetchCommit gets a commit that may be on no ref any more. The job that verifies has a token but no git credentials.
func gitFetchCommit(root, sha string) error {
	if _, err := gitRun(defaultCmdTimeout, root, "cat-file", "-e", sha+"^{commit}"); err == nil {
		return nil
	}
	res, err := gitRun(gitFetchTimeout, root, "-c", "credential.helper=!gh auth git-credential", "fetch", "--quiet", "--no-tags", "origin", sha)
	if err != nil {
		return gitFailure("fetch "+sha, res, err)
	}
	return nil
}

// gitContents returns what each commit of a range is without its place in the history: author, message, and raw diff.
func gitContents(root, revs string) ([]string, error) {
	shas, err := gitRevListReverse(root, []string{revs})
	if err != nil {
		return nil, err
	}
	contents := make([]string, len(shas))
	for i, sha := range shas {
		res, err := gitRun(defaultCmdTimeout, root, "show", "--raw", "--no-abbrev", "--no-renames", "--no-notes", "--no-show-signature", "-z",
			"--date=raw", "--format=%an%x00%ae%x00%ad%x00%B%x00", sha, "--")
		if err != nil {
			return nil, gitFailure("show "+sha, res, err)
		}
		if len(res.stdout) >= maxStdoutBytes {
			return nil, fmt.Errorf("%s が大きすぎて、中身を比べられない", sha[:7])
		}
		contents[i] = string(res.stdout)
	}
	return contents, nil
}
