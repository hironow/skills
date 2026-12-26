package core

import (
	"syscall"
	"testing"
	"time"
)

func cpuTime(t *testing.T) time.Duration {
	t.Helper()
	var started, ended, kernel, user syscall.Filetime
	process, err := syscall.GetCurrentProcess()
	if err == nil {
		err = syscall.GetProcessTimes(process, &started, &ended, &kernel, &user)
	}
	if err != nil {
		t.Fatal(err)
	}
	var used time.Duration
	for _, part := range []syscall.Filetime{kernel, user} {
		used += time.Duration(int64(part.HighDateTime)<<32|int64(part.LowDateTime)) * 100
	}
	return used
}
