// Package memwatch stops a test process that uses more memory than its
// limit, so a test that runs away cannot take the machine's memory. It works
// like the memory watcher the sweep adds to a Go run: the Go memory limit
// makes the GC run near the limit, and a finalizer that every GC re-arms
// reads runtime/metrics. It starts no goroutine, so a leak check sees
// nothing new.
package memwatch

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync/atomic"
)

// TestLimit is the memory one test process of this module may use.
const TestLimit = 2 << 30

var limit atomic.Int64

// sentinel holds a pointer so that it is not a tiny allocation, whose
// finalizer may never run.
type sentinel struct{ _ *byte }

var samples = []metrics.Sample{
	{Name: "/memory/classes/total:bytes"},
	{Name: "/memory/classes/heap/released:bytes"},
}

// Start watches this process from now on: once it uses more than limitBytes,
// it writes why to stderr and exits with 3. It lowers the Go memory limit to
// limitBytes, and never raises one set before. A negative limitBytes changes
// and stops nothing.
func Start(limitBytes int64) {
	limit.Store(limitBytes)
	debug.SetMemoryLimit(min(limitBytes, debug.SetMemoryLimit(-1)))
	runtime.SetFinalizer(&sentinel{}, check)
}

func check(*sentinel) {
	metrics.Read(samples)
	used := samples[0].Value.Uint64() - samples[1].Value.Uint64()
	if most := limit.Load(); most >= 0 && used > uint64(most) {
		_, _ = fmt.Fprintf(os.Stderr, "memwatch: this test process uses %d bytes, over its %d-byte limit; stopping\n", used, most)
		os.Exit(3)
	}
	runtime.SetFinalizer(&sentinel{}, check)
}
