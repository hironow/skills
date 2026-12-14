package sweepcore

import (
	"os"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/internal/memwatch"
)

// TestMain stops this package's tests past memwatch.TestLimit.
func TestMain(m *testing.M) {
	memwatch.Start(memwatch.TestLimit)
	os.Exit(m.Run())
}
