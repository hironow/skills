package main

// The decisions about the machine's memory, kept out of the files of one
// system so that a sweep on any system meets the same mutants.

import (
	"math"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// memoryBytes is n bytes as an int64, or 0 (unknown) when it does not fit.
func memoryBytes(n uint64) int64 {
	if n > math.MaxInt64 {
		return 0
	}
	return int64(n)
}

// cgroupLowered is physical lowered to the smallest memory limit of the
// process's cgroup and its ancestors (a container's or a CI pod's), whose
// files it reads through readFile.
func cgroupLowered(physical int64, readFile func(string) ([]byte, error)) int64 {
	self, err := readFile("/proc/self/cgroup")
	if err != nil {
		return physical
	}
	files := map[string][]byte{}
	for _, p := range sweepcore.CgroupMemoryFiles(self) {
		if b, err := readFile(p); err == nil {
			files[p] = b
		}
	}
	if limit := sweepcore.CgroupMemoryLimit(files); limit > 0 {
		return min(limit, physical)
	}
	return physical
}
