// Package selection is what the file-selection test reads: one file the
// build uses, one test file and one file a build constraint leaves out.
package selection

// Kept is in the build.
func Kept(a, b int) bool { return a == b }
