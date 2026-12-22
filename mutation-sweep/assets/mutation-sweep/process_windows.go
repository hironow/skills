//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// stopSignals stop the sweep: Ctrl-C or Ctrl-Break, and SIGTERM, which Go
// sends when the console closes, the user logs off or the system shuts down.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

// startProcessGroup makes stopping the run kill the tree of processes it
// started with taskkill /T: Windows has no process group a kill reaches.
// taskkill finds the tree by parent, so it misses a process whose parent has
// already exited. If taskkill fails, exec kills the run itself after
// WaitDelay.
func startProcessGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		taskkill := filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe")
		// G204: taskkill from the system directory, with fixed flags and the
		// run's pid
		// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		return exec.CommandContext(ctx, taskkill, "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run() //nolint:gosec // G204: see above
	}
}

// killProcessGroup does nothing on Windows: once the run has exited, taskkill
// /T can no longer find what it started.
func killProcessGroup(*exec.Cmd) {}
