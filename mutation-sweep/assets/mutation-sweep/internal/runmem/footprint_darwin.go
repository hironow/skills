package runmem

import (
	"os"
	"syscall"
	"unsafe"
)

const supported = true

// Darwin's proc_pid_rusage(pid, RUSAGE_INFO_V0) calls proc_info with
// PROC_INFO_CALL_PIDRUSAGE (9). The v0 layout is in sys/resource.h.
func footprint(pid int, _ *os.Process) (int64, error) {
	var info struct {
		UUID          [16]byte
		TimesAndSizes [7]uint64
		Footprint     int64
		Start, Exit   uint64
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_PROC_INFO, 9, uintptr(pid), 0, 0, uintptr(unsafe.Pointer(&info)), 0) //nolint:gosec // G103,G115: positive child pid and the kernel's output buffer
	if errno == syscall.ESRCH {
		return 0, os.ErrProcessDone
	}
	if errno != 0 {
		return 0, errno
	}
	return info.Footprint, nil
}
