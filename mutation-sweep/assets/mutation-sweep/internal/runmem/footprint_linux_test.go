package runmem

import (
	"errors"
	"os"
	"testing"
)

func TestALiveProcessWithoutAStatusFileIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := footprintIn(t.TempDir(), os.Getpid()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want %v", err, os.ErrNotExist)
	}
}
