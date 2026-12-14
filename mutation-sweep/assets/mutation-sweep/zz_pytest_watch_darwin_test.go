package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPytestStopsDuringAllocationWithGIL(t *testing.T) {
	uv, dir := pytestWatchProject(t)
	phase := filepath.Join(t.TempDir(), "phase")
	runner := Pytest{UV: uv, Dir: dir, TestDir: "darwin/test_one_call.py", Env: append(os.Environ(), "SWEEP_FIXTURE_PHASE="+phase), Timeout: time.Minute, MemoryCap: 128 << 20}
	res, err := runner.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	assertStoppedDuringAllocation(t, phase, res)
}
