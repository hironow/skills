package tiny

import (
	"os"
	"testing"
	"time"
)

func TestPositive(t *testing.T) {
	if Positive(0) {
		t.Error("Positive(0) is true")
	}
	if !Positive(1) {
		t.Error("Positive(1) is false")
	}
}

func TestOneOrTwo(t *testing.T) {
	if !OneOrTwo(1) || !OneOrTwo(2) {
		t.Error("OneOrTwo is false for 1 or 2")
	}
	if OneOrTwo(3) {
		t.Error("OneOrTwo(3) is true")
	}
}

func TestExpired(t *testing.T) {
	noon := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	if Expired(noon.Add(-time.Second), noon) {
		t.Error("before the deadline is expired")
	}
	if !Expired(noon, noon) {
		t.Error("at the deadline is not expired")
	}
}

// The adapter gives the tests a stripped environment: a knob of the package
// under the sweep, set in the shell that runs it, must not reach them.
func TestNoKnobReachesTheTests(t *testing.T) {
	if v, ok := os.LookupEnv("SWEEP_FIXTURE_TINY"); ok {
		t.Errorf("SWEEP_FIXTURE_TINY=%q reached the tests", v)
	}
}
