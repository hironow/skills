package lease

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)

func TestExpired(t *testing.T) {
	if !Expired(noon.Add(time.Hour), noon) {
		t.Error("an hour after the deadline is not expired")
	}
	if Expired(noon.Add(-time.Hour), noon) {
		t.Error("an hour before the deadline is expired")
	}
}

func TestRenewable(t *testing.T) {
	if !Renewable(time.Hour, 24*time.Hour, true) {
		t.Error("the holder cannot renew inside the window")
	}
	if Renewable(48*time.Hour, 24*time.Hour, false) {
		t.Error("a stranger can renew outside the window")
	}
}

func TestShortID(t *testing.T) {
	if got := ShortID("0123456789abcdef"); got != "0123456789ab" {
		t.Errorf("ShortID of 16 characters is %q", got)
	}
	if got := ShortID("0123456789ab"); got != "0123456789ab" {
		t.Errorf("ShortID of 12 characters is %q", got)
	}
	if got := ShortID("abc"); got != "abc" {
		t.Errorf("ShortID of 3 characters is %q", got)
	}
}

func TestUrgency(t *testing.T) {
	for hours, want := range map[int]string{0: "critical", 1: "critical", 2: "soon", 24: "soon", 25: "ok", 500: "ok"} {
		if got := Urgency(hours); got != want {
			t.Errorf("Urgency(%d) is %q, want %q", hours, got, want)
		}
	}
}

// TestReplay replays recorded renewal decisions. The recordings are large and
// live outside the repository; without DEPOT_REPLAY_DIR the test skips.
func TestReplay(t *testing.T) {
	dir := os.Getenv("DEPOT_REPLAY_DIR")
	if dir == "" {
		t.Skip("DEPOT_REPLAY_DIR is not set")
	}
	text, err := os.ReadFile(filepath.Join(dir, "renewals.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range strings.Split(strings.TrimSpace(string(text)), "\n") {
		f := strings.Split(row, "\t")
		remaining, _ := time.ParseDuration(f[0])
		window, _ := time.ParseDuration(f[1])
		held, _ := strconv.ParseBool(f[2])
		want, _ := strconv.ParseBool(f[3])
		if got := Renewable(remaining, window, held); got != want {
			t.Errorf("Renewable(%v, %v, %v) is %v, want %v", remaining, window, held, got, want)
		}
	}
}
