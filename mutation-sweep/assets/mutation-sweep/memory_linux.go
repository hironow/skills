package main

import (
	"os"
	"syscall"
)

// usableMemory is the machine's physical memory in bytes, from sysinfo(2),
// lowered to the smallest memory limit of the process's cgroup and its
// ancestors (a container's or a CI pod's), or 0 when it cannot be read.
func usableMemory() int64 {
	var info syscall.Sysinfo_t
	if err := syscall.Sysinfo(&info); err != nil {
		return 0
	}
	physical := memoryBytes(uint64(info.Totalram) * uint64(info.Unit)) //nolint:unconvert // Totalram is uint32 on 32-bit systems
	return cgroupLowered(physical, os.ReadFile)
}
