package core

const (
	holdTime        = 15 * secondsPerMinute
	maxExpiredHolds = 2
)

// Ask records that sha waits for an approval. Only a change that lost an approval before holds the line meanwhile.
func (l Line) Ask(number int, sha string, now int64) Line {
	return l.write(number, sha, now, func(c *LineChange) {
		c.Until = now
		if c.AskedAt == 0 {
			c.AskedAt = now
		}
		switch {
		case c.LostApprovals == 0:
		case c.ExpiredHolds >= maxExpiredHolds:
			c.HoldUntil = untilAnswer
		case now < c.AskedAt+holdTime:
			c.HoldUntil = c.AskedAt + holdTime
		}
	})
}

// Answered puts an approved change back in the line while its run starts again.
func (l Line) Answered(number int, sha string, now int64) Line {
	return l.write(number, sha, now, func(c *LineChange) { c.Until, c.HoldUntil = now+runLease, 0 })
}
