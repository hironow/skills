// Package runmem samples a staged test process while its caller waits for it.
package runmem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

type Monitor struct {
	limit  int64
	pytest bool
}

// Bun samples the direct child, including while it loads project preloads.
func Bun(limit int64) Monitor {
	return Monitor{limit: limit}
}

// Pytest samples the interpreter on macOS. With uv it can be a grandchild.
func Pytest(limit int64) Monitor {
	if runtime.GOOS == "darwin" {
		return Monitor{limit: limit, pytest: true}
	}
	return Monitor{}
}

// Wait joins cmd and returns any marks observed outside the interpreter.
// stop cancels the owned command tree. The reported pid is only read.
func (m Monitor) Wait(cmd *exec.Cmd, stop context.CancelFunc, markPath string) ([]byte, error) {
	if m.limit == 0 || !supported {
		return nil, cmd.Wait()
	}
	process := cmd.Process
	if runtime.GOOS == "windows" {
		// Wait releases its handle as soon as the process exits, even if
		// it is still waiting for a descendant to close an output pipe.
		p, err := os.FindProcess(process.Pid)
		if err != nil {
			stop()
			_ = cmd.Wait()
			return nil, err
		}
		defer func() { _ = p.Release() }()
		process = p
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	pid := cmd.Process.Pid
	if m.pytest {
		pid = 0
	}
	var mark []byte
	for {
		select {
		case <-exited:
			return mark, waitErr
		case <-ticker.C:
		}
		if pid == 0 {
			got, err := interpreterPID(markPath + ".pid")
			if err != nil {
				stop()
				<-exited
				return nil, err
			}
			if got == 0 {
				continue
			}
			pid = got
		}
		used, err := footprint(pid, process)
		switch {
		case errors.Is(err, os.ErrProcessDone):
			<-exited
			return mark, waitErr
		case err != nil:
			stop()
			<-exited
			return nil, fmt.Errorf("sample memory of pid %d: %w", pid, err)
		case used > m.limit:
			mark = fmt.Appendf(mark, "exceeded %d %d\n", used, m.limit)
			stop()
			<-exited
			return mark, waitErr
		case used > m.limit/2 && len(mark) == 0:
			mark = fmt.Appendf(mark, "half %d %d\n", used, m.limit)
		}
	}
}

// The plugin publishes the complete decimal pid with rename.
func interpreterPID(path string) (int, error) {
	f, err := os.Open(path) //nolint:gosec // G304: fixed sidecar inside the run's private directory
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 32))
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(string(b))
	if err != nil || pid < 1 {
		return 0, fmt.Errorf("invalid pytest pid %q", b)
	}
	return pid, nil
}
