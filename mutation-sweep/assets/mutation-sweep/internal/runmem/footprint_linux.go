package runmem

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

const supported = true

func footprint(pid int, _ *os.Process) (int64, error) {
	return footprintIn(fmt.Sprintf("/proc/%d", pid), pid)
}

// footprintIn reads the procfs directory of a process.
func footprintIn(dir string, pid int) (int64, error) {
	f, err := os.Open(dir + "/status") //nolint:gosec // G304: the directory of a numeric child pid in procfs
	if errors.Is(err, syscall.ESRCH) || (errors.Is(err, os.ErrNotExist) && syscall.Kill(pid, 0) == syscall.ESRCH) {
		return 0, os.ErrProcessDone
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var kib int64
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := lines.Text()
		if !strings.HasPrefix(line, "VmRSS:") && !strings.HasPrefix(line, "VmSwap:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "kB" {
			return 0, fmt.Errorf("invalid proc status line %q", line)
		}
		n, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, err
		}
		kib += n
	}
	if errors.Is(lines.Err(), syscall.ESRCH) {
		return 0, os.ErrProcessDone
	}
	return kib * 1024, lines.Err()
}
