package main

import (
	"bytes"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// cappedBuffer keeps the first limit bytes written to it and drops the rest,
// while still taking every write whole, so a run that writes without end
// neither blocks on its pipe nor grows the sweep's memory. cut reports whether
// it dropped anything.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
	cut   bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	keep := min(len(p), c.limit-c.buf.Len())
	if keep < len(p) {
		c.cut = true
	}
	c.buf.Write(p[:keep])
	return len(p), nil
}

// Bytes is what the buffer kept.
func (c *cappedBuffer) Bytes() []byte { return c.buf.Bytes() }

// outputCap is limit, or sweepcore.OutputCap when limit is not set.
func outputCap(limit int) int {
	if limit > 0 {
		return limit
	}
	return sweepcore.OutputCap
}
