// Package tiny is what the adapter test sweeps: three functions whose mutants
// the tests catch, one of them a mutant vet would refuse to build.
package tiny

import "time"

// Positive reports whether n is above zero.
func Positive(n int) bool { return n > 0 }

// OneOrTwo reports whether x is 1 or 2. Its || turned into && is the
// "suspect and" vet refuses.
func OneOrTwo(x int) bool { return x == 1 || x == 2 }

// Expired reports whether deadline has passed (from deadline onwards).
func Expired(now, deadline time.Time) bool { return !now.Before(deadline) }
