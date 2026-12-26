package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// lineWriteTries is how often a job tries to write the line. Each lost try means that somebody else wrote, so it is more than the
// writers that can come at the same moment.
const lineWriteTries = 30

var (
	errLineMoved   = errors.New("another change wrote the line first")
	errPushRefused = errors.New("push が拒否された")
)

// lineState is the line on the remote and the refs that were there at the same moment.
type lineState struct {
	core.LineRefs
	line core.Line
	// old is the line on core.OldLineRef.
	old core.Line
}

func readLine(root, queuePrefix string) (lineState, error) {
	res, err := gitRun(gitFetchTimeout, root, "ls-remote", "origin", core.OldLineRef, "refs/heads/*")
	if err != nil {
		return lineState{}, gitFailure("ls-remote", res, err)
	}
	state := lineState{LineRefs: core.ParseLineRefs(string(res.stdout), queuePrefix), line: core.NewLine()}
	if state.Commit != "" {
		if state.line, err = showLine(root, state.Commit, lineRef(queuePrefix)); err != nil {
			return lineState{}, err
		}
		if err := state.line.CheckVersion(); err != nil {
			return state, err
		}
	}
	if state.Old != "" {
		if state.old, err = showLine(root, state.Old, core.OldLineRef); err != nil {
			return lineState{}, err
		}
		if state.line, err = state.line.Follow(state.old); err != nil {
			return state, err
		}
	}
	return state, state.CheckLine(state.old, queuePrefix)
}

func lineRef(queuePrefix string) string { return "refs/heads/" + core.LineBranch(queuePrefix) }

// showLine reads the line of a commit that ref had on the remote.
func showLine(root, commit, ref string) (core.Line, error) {
	show := []string{"show", "-s", "--format=%B", commit}
	res, err := gitRun(defaultCmdTimeout, root, show...)
	if err != nil { // somebody else wrote it
		if res, err := gitRun(gitFetchTimeout, root, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--refmap=", "origin", ref); err != nil {
			return core.Line{}, gitFailure("fetch "+ref, res, err)
		}
		res, err = gitRun(defaultCmdTimeout, root, show...)
	}
	if err != nil {
		return core.Line{}, gitFailure("show "+ref, res, err)
	}
	line, err := parseLine(string(res.stdout))
	if err != nil {
		return core.Line{}, fmt.Errorf("%s: %w", ref, err)
	}
	return line, nil
}

// parseLine reads the line from the message of a commit.
func parseLine(message string) (core.Line, error) {
	line := core.NewLine()
	if err := json.Unmarshal([]byte(core.StateOf(message)), &line); err != nil {
		return core.Line{}, err
	}
	return line.Printable(), nil
}

// retireOldLine stops the tbd before this one from writing its line. It runs when the trunk has this tbd, because until then the
// jobs of the trunk still need that line.
func retireOldLine(root string) error {
	res, err := gitRun(gitFetchTimeout, root, "ls-remote", "origin", core.OldLineRef)
	if err != nil {
		return gitFailure("ls-remote", res, err)
	}
	commit := core.ParseLineRefs(string(res.stdout), "").Old
	if commit == "" {
		return nil
	}
	old, err := showLine(root, commit, core.OldLineRef)
	if err != nil {
		return err
	}
	retired, ok := old.Retire()
	if !ok {
		return nil
	}
	if commit, err = commitLine(root, commit, retired); err != nil {
		return err
	}
	if res, err := gitRun(gitFetchTimeout, root, "push", "--no-verify", "--quiet", "origin", commit+":"+core.OldLineRef); err != nil {
		return gitFailure("push "+core.OldLineRef, res, err)
	}
	return nil
}

// updateLine writes what change makes of the line, and computes it again when somebody else wrote meanwhile.
func updateLine(root, queuePrefix string, change func(line core.Line) core.Line) error {
	var err error
	for range lineWriteTries {
		var state lineState
		if state, err = readLine(root, queuePrefix); err != nil {
			return err
		}
		if _, err = pushLine(root, queuePrefix, state, change(state.line)); !errors.Is(err, errLineMoved) {
			return err
		}
	}
	return err
}

// pushLine writes the state that follows from, and returns its commit. The error is errLineMoved when from is not the latest any
// more.
func pushLine(root, queuePrefix string, from lineState, line core.Line) (commit string, err error) {
	from.line.Title = line.Title
	if reflect.DeepEqual(from.line, line) {
		return from.Commit, nil
	}
	commit, err = commitLine(root, from.Commit, line)
	if err != nil {
		return "", err
	}
	res, err := gitRun(gitFetchTimeout, root, "push", "--quiet", "origin", commit+":"+lineRef(queuePrefix))
	if err == nil {
		return commit, nil
	}
	if now, readErr := readLine(root, queuePrefix); readErr == nil && now.Commit != from.Commit {
		return "", errLineMoved
	}
	return "", gitFailure("push "+lineRef(queuePrefix), res, err)
}

// pushWithLine pushes refs and the line that follows from. Either all of them move, or none. It leaves out the pre-push hook,
// which knows only the commit that is checked out: terminal.check does the same checks before.
func pushWithLine(root, queuePrefix, from string, line core.Line, refs ...string) (output string, err error) {
	commit, err := commitLine(root, from, line)
	if err != nil {
		return err.Error() + "\n", err
	}
	res, err := gitRun(gitFetchTimeout, root, append([]string{"push", "--no-verify", "--quiet", "--atomic", "origin", commit + ":" + lineRef(queuePrefix)}, refs...)...)
	return string(res.stdout) + string(res.stderr), err
}

// pushMove is pushWithLine for a move that was decided on state. The error is errLineMoved when the line or a branch is
// something else by now, and errPushRefused when it is not.
func pushMove(root, queuePrefix string, state lineState, line core.Line, refs ...string) (output string, err error) {
	output, err = pushWithLine(root, queuePrefix, state.Commit, line, refs...)
	if err == nil {
		return output, nil
	}
	latest, readErr := readLine(root, queuePrefix)
	switch {
	case readErr != nil:
		return output, readErr
	case !reflect.DeepEqual(latest.LineRefs, state.LineRefs):
		return output, errLineMoved
	default:
		return output, errPushRefused
	}
}

// commitLine writes a commit that follows parent, so that a push of it is refused once parent is not the latest. It has no files:
// GitHub reads the workflows of a push from its commit, so a push of the line starts none.
func commitLine(root, parent string, line core.Line) (string, error) {
	state, err := json.MarshalIndent(line, "", "  ")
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
	res, err := runExec(ctx, "", withoutGitEnv(os.Environ()), strings.NewReader(line.Message(string(state))), "git", append(args, strings.TrimSpace(string(tree.stdout)))...)
	if err != nil {
		return "", gitFailure("commit-tree", res, err)
	}
	return strings.TrimSpace(string(res.stdout)), nil
}

func gitFailure(what string, res cmdResult, err error) error {
	return commandFailure("git "+what, res, err)
}
