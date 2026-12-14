package selection

import "testing"

func TestKept(t *testing.T) {
	if !Kept(1, 1) {
		t.Error("Kept(1, 1) is false")
	}
}
