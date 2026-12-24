package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

const stoppedGHSource = `package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	endpoint := os.Args[len(os.Args)-1]
	if strings.HasSuffix(endpoint, "/protection") {
		fmt.Fprintln(os.Stderr, "gh: Branch not protected (HTTP 404)")
	}
	if !strings.HasPrefix(endpoint, "slow") {
		self, _ := os.FindProcess(os.Getpid())
		_ = self.Kill()
	}
	time.Sleep(time.Minute)
}
`

func TestAFailedGHCallSaysWhatStoppedGH(t *testing.T) {
	dir := t.TempDir()
	noProgram := filepath.Join(dir, "gh.exe")
	writeFile(t, noProgram, "no program", 0o755)
	fake := buildFakeGH(t, stoppedGHSource)
	if runtime.GOOS == "windows" {
		fake = filepath.Join(fake, "gh.exe")
	} else {
		fake = filepath.Join(fake, "gh")
	}

	type call struct {
		name, bin, endpoint string
		timeout             time.Duration
		want                string
	}
	calls := []call{
		{"gh is not there", filepath.Join(dir, "missing", "gh.exe"), "repos/o/r", time.Minute, "gh unavailable: exec: "},
		{"gh cannot be started", noProgram, "repos/o/r", time.Minute, "gh api GET repos/o/r: fork/exec "},
		{"gh takes too long", fake, "slow", 100 * time.Millisecond, "context deadline exceeded"},
		{"gh gave its reason first", fake, "repos/o/r/protection", time.Minute, ": " + core.GHBranchNotProtected},
	}
	if runtime.GOOS != "windows" {
		calls = append(calls, call{"a signal stops gh", fake, "repos/o/r", time.Minute, "gh api GET repos/o/r failed (exit -1): signal: killed"})
	}
	for _, tc := range calls {
		gh := newGHClient()
		gh.bin, gh.timeout = tc.bin, tc.timeout
		if _, err := gh.api("GET", tc.endpoint, nil, false); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}
