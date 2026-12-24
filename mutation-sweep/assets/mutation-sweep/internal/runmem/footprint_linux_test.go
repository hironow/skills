package runmem

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// The kernel finds the directory of a process first and opens the file in it second. A process that ends in between is
// ESRCH, not ENOENT. The open directory of an ended child holds that moment.
func TestAChildThatEndsWhileItsMemoryIsReadIsDone(t *testing.T) {
	t.Parallel()
	child := exec.CommandContext(t.Context(), "sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	dir, openErr := os.Open(fmt.Sprintf("/proc/%d", child.Process.Pid))
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	if openErr != nil {
		t.Fatal(openErr)
	}
	defer dir.Close()
	ended := fmt.Sprintf("/proc/self/fd/%d", dir.Fd())
	if _, err := os.ReadFile(ended + "/status"); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("the status of an ended child: %v, want %v", err, syscall.ESRCH)
	}
	if _, err := footprintIn(ended, child.Process.Pid); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("err = %v, want %v", err, os.ErrProcessDone)
	}
}

func TestALiveProcessWithoutAStatusFileIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := footprintIn(t.TempDir(), os.Getpid()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want %v", err, os.ErrNotExist)
	}
}
