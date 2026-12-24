package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const lineWriteTries = 5

var errLineMoved = errors.New("another change wrote " + core.LineRef + " first")

// lineState is the line on the remote, the commit that holds it, and the queue branches that exist, without the prefix.
type lineState struct {
	line   core.Line
	commit string
	queued []string
}

func readLine(root, queuePrefix string) (lineState, error) {
	res, err := gitRun(gitFetchTimeout, root, "ls-remote", "origin", core.LineRef, "refs/heads/"+queuePrefix+"*")
	if err != nil {
		return lineState{}, gitFailure("ls-remote", res, err)
	}
	state := lineState{line: core.NewLine()}
	state.commit, state.queued = core.ParseLineRefs(string(res.stdout), queuePrefix)
	if state.commit == "" {
		return state, nil
	}
	if _, err := gitRun(defaultCmdTimeout, root, "cat-file", "-e", state.commit); err != nil {
		if res, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", core.LineRef); err != nil {
			return lineState{}, gitFailure("fetch "+core.LineRef, res, err)
		}
	}
	res, err = gitRun(defaultCmdTimeout, root, "show", "-s", "--format=%B", state.commit)
	if err != nil {
		return lineState{}, gitFailure("show "+core.LineRef, res, err)
	}
	if err := json.Unmarshal(res.stdout, &state.line); err != nil {
		return lineState{}, fmt.Errorf("%s: %w", core.LineRef, err)
	}
	return state, state.line.CheckVersion()
}

// updateLine writes what change makes of the line, and computes it again when somebody else wrote meanwhile.
func updateLine(root, queuePrefix string, change func(line core.Line, queued []string) core.Line) error {
	var err error
	for range lineWriteTries {
		var state lineState
		if state, err = readLine(root, queuePrefix); err != nil {
			return err
		}
		if err = pushLine(root, queuePrefix, state, change(state.line, state.queued)); !errors.Is(err, errLineMoved) {
			return err
		}
	}
	return err
}

// pushLine writes the state that follows from; the error is errLineMoved when from is not the latest any more.
func pushLine(root, queuePrefix string, from lineState, line core.Line) error {
	if slices.Equal(from.line.Changes, line.Changes) {
		return nil
	}
	commit, err := commitLine(root, from.commit, line)
	if err != nil {
		return err
	}
	res, err := gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", commit+":"+core.LineRef)
	if err == nil {
		return nil
	}
	if now, readErr := readLine(root, queuePrefix); readErr == nil && now.commit != from.commit {
		return errLineMoved
	}
	return gitFailure("push "+core.LineRef, res, err)
}

// commitLine writes a commit that follows parent, so that a push of it is refused once parent is not the latest.
func commitLine(root, parent string, line core.Line) (string, error) {
	message, err := json.MarshalIndent(line, "", "  ")
	if err != nil {
		return "", err
	}
	tree, err := gitRun(defaultCmdTimeout, root, "mktree")
	if err != nil {
		return "", gitFailure("mktree", tree, err)
	}
	args := []string{"-C", root, "-c", "user.name=tbd", "-c", "user.email=tbd@localhost", "commit-tree", "-F", "-"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultCmdTimeout)
	defer cancel()
	res, err := runExec(ctx, "", withoutGitEnv(os.Environ()), bytes.NewReader(message), "git", append(args, strings.TrimSpace(string(tree.stdout)))...)
	if err != nil {
		return "", gitFailure("commit-tree", res, err)
	}
	return strings.TrimSpace(string(res.stdout)), nil
}

func gitFailure(what string, res cmdResult, err error) error {
	return fmt.Errorf("git %s: %w: %s", what, err, strings.TrimSpace(string(res.stderr)))
}
