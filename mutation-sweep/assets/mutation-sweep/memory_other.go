//go:build !darwin && !linux && !windows

package main

// usableMemory is 0, unknown: the tool reads the memory only on the systems
// it ships to.
func usableMemory() int64 { return 0 }
