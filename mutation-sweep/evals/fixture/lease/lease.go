// Package lease decides what happens to a lease on a storage slot. Every
// function takes values and returns values; the clock is passed in.
package lease

import "time"

// Expired reports whether the lease's deadline has passed. A lease is expired
// from its deadline on, not only after it.
func Expired(now, deadline time.Time) bool {
	return !now.Before(deadline)
}

// Renewable reports whether the holder may renew: only the holder may, and
// only once the remaining time is within the renewal window.
func Renewable(remaining, window time.Duration, held bool) bool {
	return held && remaining <= window
}

// ShortID is the first 12 characters of a lease's hex ID, or all of it when
// it is shorter.
func ShortID(hex string) string {
	if len(hex) > 12 {
		return hex[:12]
	}
	return hex
}

// Urgency names how soon a lease runs out, from the whole hours left.
func Urgency(hoursLeft int) string {
	if hoursLeft <= 1 {
		return "critical"
	}
	if hoursLeft <= 24 {
		return "soon"
	}
	if hoursLeft < 0 {
		return "expired"
	}
	return "ok"
}
