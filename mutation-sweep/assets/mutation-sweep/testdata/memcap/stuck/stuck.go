// Package stuck holds its test process's one finalizer goroutine from
// initialization on, so no finalizer runs after that, and then grows to 48 MiB.
package stuck

import (
	"runtime"
	"time"
)

// Table is built at initialization, after the finalizers are held.
var Table = grow(48 << 20)

type blocker struct{ next *blocker }

func grow(limit int) [][]byte {
	holdFinalizers()
	var keep [][]byte
	for total := 0; total < limit; total += 1 << 20 {
		b := make([]byte, 1<<20)
		for i := range b {
			b[i] = 1
		}
		keep = append(keep, b)
	}
	return keep
}

// holdFinalizers returns once a finalizer that never returns has started:
// the runtime runs every finalizer on that one goroutine.
func holdFinalizers() {
	started := make(chan struct{})
	runtime.SetFinalizer(&blocker{}, func(*blocker) {
		close(started)
		select {}
	})
	for {
		runtime.GC()
		select {
		case <-started:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}
