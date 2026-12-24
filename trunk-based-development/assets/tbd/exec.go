package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	defaultCmdTimeout = 30 * time.Second
	maxStdoutBytes    = 16 << 20
	maxStderrBytes    = 256 << 10
	// outputWait is how long the output of a program may stay open after its end, when a program that it started keeps it open.
	// What that program writes later is lost.
	outputWait = 2 * time.Second
)

type cmdResult struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.limit - l.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			l.buf.Write(p[:rem])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

// tailBuffer keeps the last limit bytes, where a build says why it failed.
type tailBuffer struct {
	buf   []byte
	limit int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	t.buf = t.buf[max(0, len(t.buf)-t.limit):]
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }

// runExec runs a program until ctx ends. The error is that of ctx when it ended the program.
func runExec(ctx context.Context, dir string, env []string, stdin io.Reader, name string, args ...string) (cmdResult, error) {
	// callers pass fixed binary names (git, gh, bash)
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: callers pass fixed binary names (git, gh, bash)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	cmd.Stdin = stdin
	stdout := &limitedBuffer{limit: maxStdoutBytes}
	stderr := &limitedBuffer{limit: maxStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = outputWait
	err := cmd.Run()
	res := cmdResult{
		stdout: stdout.buf.Bytes(),
		stderr: stderr.buf.Bytes(),
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return res, nil
	}
	res.exitCode = -1
	// Windows gives a program that was ended the code 1, which is an answer of some git commands.
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.exitCode = exitErr.ExitCode()
	}
	return res, err
}

// commandFailure says what failed, and why in the program's own words.
func commandFailure(what string, res cmdResult, err error) error {
	return fmt.Errorf("%s: %w: %s", what, err, strings.TrimSpace(string(res.stderr)))
}

func writeGitHubStepSummary(text string) error {
	if text == "" {
		return nil
	}
	return appendToRunnerFile("GITHUB_STEP_SUMMARY", text+"\n")
}

// appendToRunnerFile adds text to the file that GitHub Actions names in an environment variable. Elsewhere there is none.
func appendToRunnerFile(variable, text string) error {
	path := os.Getenv(variable)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // G304: the runner sets it
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.WriteString(f, text)
	return err
}

func currentRepoRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return gitRepoRoot(cwd)
}
