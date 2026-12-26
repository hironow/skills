package core

import (
	"strings"
	"testing"
)

func TestExceedsGuardLimit(t *testing.T) {
	line := strings.Repeat("a", maxGuardLineBytes)
	total := strings.Repeat(strings.Repeat("a", 1023)+"\n", maxGuardTotalBytes/1024)
	for name, tc := range map[string]struct {
		src  string
		want bool
	}{
		"a line at the limit":       {line, false},
		"a line behind the limit":   {line + "a", true},
		"a script at the limit":     {total, false},
		"a script behind the limit": {total + "a", true},
	} {
		if got := exceedsGuardLimit(tc.src); got != tc.want {
			t.Errorf("%s: exceedsGuardLimit = %t, want %t", name, got, tc.want)
		}
	}
}

func TestSpendStopsBehindTheLimit(t *testing.T) {
	s := evalState{}
	if !s.spend(maxCodeBytes) || s.exceedsLimit {
		t.Error("spend stops at the limit")
	}
	if s.spend(1) || !s.exceedsLimit || !s.runsUnseenCode {
		t.Error("spend goes on behind the limit")
	}
}
