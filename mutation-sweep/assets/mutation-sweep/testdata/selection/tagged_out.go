//go:build mutation_sweep_never_set

package selection

// TaggedOut is behind a tag no build sets.
func TaggedOut(a, b int) bool { return a < b }
