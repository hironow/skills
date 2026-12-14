package main

import "testing"

func TestCappedBufferKeepsTheFirstBytesAndTakesEveryWrite(t *testing.T) {
	// given a buffer that keeps 8 bytes
	b := &cappedBuffer{limit: 8}

	// when more than that is written
	for _, p := range []string{"hello", "world!!", "more"} {
		n, err := b.Write([]byte(p))

		// then every write is taken whole, so the writer never blocks
		if n != len(p) || err != nil {
			t.Fatalf("Write(%q) = %d, %v, want %d, nil", p, n, err, len(p))
		}
	}

	// and only the first 8 bytes are kept, and the buffer says it cut
	if got := string(b.Bytes()); got != "hellowor" || !b.cut {
		t.Fatalf("kept %q, cut %v, want %q and cut", got, b.cut, "hellowor")
	}
}

func TestCappedBufferThatIsNeverFullDoesNotCut(t *testing.T) {
	b := &cappedBuffer{limit: 8}
	_, _ = b.Write([]byte("12345678"))
	if got := string(b.Bytes()); got != "12345678" || b.cut {
		t.Fatalf("kept %q, cut %v, want all 8 bytes and no cut", got, b.cut)
	}
}
