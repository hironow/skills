package main

import (
	"bytes"
	"runtime"
	"testing"
	"time"
)

func TestOne(t *testing.T) {
	if one() != 1 {
		t.Fatal("one")
	}
}

// TestNoGoroutineOfTheMemoryWatcher reads the goroutines as a leak check
// does, after the GC has run the sweep's memory watcher. The watcher's
// finalizer may be running at one reading, so, like a leak check, it
// retries: a goroutine the watcher started would show at every reading.
func TestNoGoroutineOfTheMemoryWatcher(t *testing.T) {
	runtime.GC()
	buf := make([]byte, 1<<20)
	for i := 0; i < 20; i++ {
		n := runtime.Stack(buf, true)
		if !bytes.Contains(buf[:n], []byte("zz_mutation_sweep_memcap")) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("a goroutine of the memory watcher:\n%s", buf)
}
