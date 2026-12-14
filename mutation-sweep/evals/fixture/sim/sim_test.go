// Package sim runs the lease decisions through a year of simulated hours.
package sim

import (
	"testing"
	"time"

	"example.com/depot/lease"
)

func TestAYearOfLeases(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	deadline := start.Add(30 * 24 * time.Hour)
	window := 24 * time.Hour
	for h := range 365 * 24 {
		now := start.Add(time.Duration(h) * time.Hour)
		remaining := deadline.Sub(now)
		if got, want := lease.Expired(now, deadline), remaining <= 0; got != want {
			t.Fatalf("hour %d: Expired is %v, want %v", h, got, want)
		}
		for _, held := range []bool{true, false} {
			want := held && remaining <= window
			if got := lease.Renewable(remaining, window, held); got != want {
				t.Fatalf("hour %d, held %v: Renewable is %v, want %v", h, held, got, want)
			}
		}
	}
}
