package half

import (
	"runtime"
	"testing"
)

func TestFill(t *testing.T) {
	t.Log("starting bounded allocation")
	Fill(40 << 20)
	// the watcher checks at a GC; make one happen past half the cap
	runtime.GC()
	runtime.GC()
	if len(Keep) != 40 {
		t.Fatal(len(Keep))
	}
}
