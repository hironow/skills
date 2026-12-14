package main

import (
	"encoding/binary"
	"syscall"
)

// usableMemory is the machine's physical memory in bytes, from the
// hw.memsize sysctl, or 0 when it cannot be read.
func usableMemory() int64 {
	s, err := syscall.Sysctl("hw.memsize")
	if err != nil {
		return 0
	}
	// the value is 8 little-endian bytes; Sysctl drops a trailing zero byte
	var b [8]byte
	copy(b[:], s)
	return memoryBytes(binary.LittleEndian.Uint64(b[:]))
}
