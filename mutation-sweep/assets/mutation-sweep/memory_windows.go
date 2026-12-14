package main

import (
	"syscall"
	"unsafe"
)

// memoryStatusEx is the MEMORYSTATUSEX structure GlobalMemoryStatusEx fills.
type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

var globalMemoryStatusEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// usableMemory is the machine's physical memory in bytes, from
// GlobalMemoryStatusEx, or 0 when it cannot be read.
func usableMemory() int64 {
	var st memoryStatusEx
	st.length = uint32(unsafe.Sizeof(st))
	ok, _, _ := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&st))) //nolint:gosec // G103: the Windows call takes the structure's address
	if ok == 0 {
		return 0
	}
	return memoryBytes(st.totalPhys)
}
