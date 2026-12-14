package core

import (
	"os"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/internal/memwatch"
)

// TestMain stops this package's tests past memwatch.TestLimit.
func TestMain(m *testing.M) {
	memwatch.Start(memwatch.TestLimit)
	os.Exit(m.Run())
}
