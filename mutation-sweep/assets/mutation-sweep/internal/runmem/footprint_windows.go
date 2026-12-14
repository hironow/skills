package runmem

import (
	"os"
	"syscall"
	"unsafe"
)

const supported = true

var getProcessMemoryInfo = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func footprint(_ int, process *os.Process) (int64, error) {
	var counters struct {
		Size, PageFaults           uint32
		PeakWorkingSet, WorkingSet uintptr
		QuotaAndPagefile           [6]uintptr
	}
	counters.Size = uint32(unsafe.Sizeof(counters))
	var queryErr error
	err := process.WithHandle(func(handle uintptr) {
		state, err := syscall.WaitForSingleObject(syscall.Handle(handle), 0)
		if err != nil {
			queryErr = err
			return
		}
		if state == syscall.WAIT_OBJECT_0 {
			queryErr = os.ErrProcessDone
			return
		}
		ok, _, callErr := getProcessMemoryInfo.Call(handle, uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size)) //nolint:gosec // G103: PROCESS_MEMORY_COUNTERS output buffer
		if ok == 0 {
			queryErr = callErr
			if state, _ := syscall.WaitForSingleObject(syscall.Handle(handle), 0); state == syscall.WAIT_OBJECT_0 {
				queryErr = os.ErrProcessDone
			}
		}
	})
	if err != nil {
		return 0, err
	}
	return int64(counters.WorkingSet), queryErr //nolint:gosec // G115: the working set fits in the process address space
}
