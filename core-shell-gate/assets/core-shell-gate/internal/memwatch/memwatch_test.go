package memwatch

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain runs the tests under the watcher, as every test package of this
// module does, or plays the child MEMWATCH_TEST_CHILD names.
func TestMain(m *testing.M) {
	if mode := os.Getenv("MEMWATCH_TEST_CHILD"); mode != "" {
		os.Exit(child(mode))
	}
	Start(TestLimit)
	os.Exit(m.Run())
}

const childLimit = 64 << 20

var kept [][]byte

// child watches itself at childLimit and then, by mode:
//   - grow: keeps 256 MiB live and gives the watcher GCs for 5 s;
//   - small: keeps 8 MiB live and gives the watcher a few GCs;
//   - limit: prints the Go memory limit;
//   - lower: had a 32 MiB limit before Start, and prints the limit.
func child(mode string) int {
	if mode == "lower" {
		debug.SetMemoryLimit(32 << 20)
	}
	Start(childLimit)
	switch mode {
	case "grow":
		for range 256 {
			kept = append(kept, make([]byte, 1<<20))
		}
		for range 100 {
			runtime.GC()
			time.Sleep(50 * time.Millisecond)
		}
	case "small":
		kept = append(kept, make([]byte, 8<<20))
		for range 5 {
			runtime.GC()
			time.Sleep(10 * time.Millisecond)
		}
	case "limit", "lower":
		fmt.Print(debug.SetMemoryLimit(-1))
	default:
		return 2
	}
	return 0
}

// runChild runs the test binary as the child of mode and returns its exit
// code and what it wrote.
func runChild(t *testing.T, mode string) (int, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.Command(exe) //nolint:gosec // G204: the test binary itself, as a child
	// the child's own memory knobs are fixed, so what the tests see does not
	// depend on the shell's GOMEMLIMIT or GOGC
	cmd.Env = append(os.Environ(), "MEMWATCH_TEST_CHILD="+mode, "GOMEMLIMIT=off", "GOGC=100")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String()
}

func TestAProcessPastItsLimitStops(t *testing.T) {
	t.Parallel()
	// when a process keeps 256 MiB live under a 64 MiB watch
	code, out := runChild(t, "grow")

	// then the watcher stops it and says why
	if code != 3 || !strings.Contains(out, "over its "+strconv.Itoa(childLimit)+"-byte limit") {
		t.Fatalf("exit %d, output %q; want 3 and the reason", code, out)
	}
}

func TestAProcessUnderItsLimitRuns(t *testing.T) {
	t.Parallel()
	// when a process keeps 8 MiB live under a 64 MiB watch
	code, out := runChild(t, "small")

	// then it runs to its end
	if code != 0 {
		t.Fatalf("exit %d, output %q; want 0", code, out)
	}
}

func TestStartSetsTheGoMemoryLimitButNeverRaisesIt(t *testing.T) {
	t.Parallel()
	for mode, want := range map[string]int{"limit": childLimit, "lower": 32 << 20} {
		code, out := runChild(t, mode)
		if code != 0 || out != strconv.Itoa(want) {
			t.Errorf("%s: exit %d, limit %q; want %d", mode, code, out, want)
		}
	}
}
