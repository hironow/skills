//go:build !unix && !windows

package main

import (
	"os"
	"os/exec"
)

// stopSignals stop the sweep: an interrupt is the one signal every system
// has.
var stopSignals = []os.Signal{os.Interrupt}

// startProcessGroup leaves cmd as it is: stopping the run kills only the
// runner on this system.
func startProcessGroup(*exec.Cmd) {}

// killProcessGroup does nothing on this system.
func killProcessGroup(*exec.Cmd) {}
