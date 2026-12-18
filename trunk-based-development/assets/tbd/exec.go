package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

const (
	defaultCmdTimeout = 30 * time.Second
	maxStdoutBytes    = 16 << 20
	maxStderrBytes    = 256 << 10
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
	err := cmd.Run()
	res := cmdResult{
		stdout: stdout.buf.Bytes(),
		stderr: stderr.buf.Bytes(),
	}
	if err == nil {
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.exitCode = exitErr.ExitCode()
	} else {
		res.exitCode = -1
	}
	return res, err
}

func writeGitHubStepSummary(text string) error {
	path := os.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" || text == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // G304: GITHUB_STEP_SUMMARY is set by GitHub Actions runner
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = fmt.Fprintln(f, text)
	return err
}

func currentRepoRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return gitRepoRoot(cwd)
}
