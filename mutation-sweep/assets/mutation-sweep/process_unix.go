//go:build unix

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// stopSignals stop the sweep: Ctrl-C, SIGTERM, and SIGHUP from a closed
// terminal.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// startProcessGroup makes cmd the leader of a process group of its own, and
// stopping the run kill that whole group: the processes the run starts stay
// in it unless they leave it on purpose (a new session or group).
func startProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// killProcessGroup kills what is left of cmd's process group once cmd has
// exited: a process the run started and did not wait for.
func killProcessGroup(cmd *exec.Cmd) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
