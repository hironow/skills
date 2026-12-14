//go:build !windows && !linux && !darwin

package runmem

import "os"

const supported = false

func footprint(int, *os.Process) (int64, error) { return 0, nil }
