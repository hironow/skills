// Package testrun holds what one run of a package's tests returns. The sweep's
// TestRunner port, its language adapters, and its fake all speak it.
package testrun

// Result is one run of a test runner: its structured event or JUnit report
// stream, what it wrote to stderr (or diagnostic output), its exit code, and
// whether the runner itself stopped the run at its timeout. OutputCut is
// whether the run wrote more than the sweep keeps of it, so that Stream or
// Stderr holds only the first part. Mark is what the run's memory watcher
// wrote to its mark file, empty when it wrote nothing.
type Result struct {
	Stream    []byte
	Stderr    []byte
	ExitCode  int
	TimedOut  bool
	OutputCut bool
	Mark      []byte
}
