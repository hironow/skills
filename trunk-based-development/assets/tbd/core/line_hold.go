package core

const (
	holdTime        = 15 * secondsPerMinute
	maxExpiredHolds = 2
)

// Ask records that sha waits for an approval. Only a change that lost an approval before holds the line meanwhile. A run
// that asks again for the same commit, because only some of its approvals came, keeps the hold of the first request.
func (l Line) Ask(number int, sha string, now int64) Line {
	return l.write(number, sha, now, func(c *LineChange) {
		c.Until = now
		if c.AskedAt == 0 {
			c.AskedAt = now
			c.HoldFor = holdFor(c.LostApprovals, c.ExpiredHolds)
		}
		switch {
		case c.HoldFor == untilAnswer:
			c.HoldUntil = untilAnswer
		case now < c.AskedAt+c.HoldFor:
			c.HoldUntil = c.AskedAt + c.HoldFor
		}
	})
}

func holdFor(lostApprovals, expiredHolds int) int64 {
	switch {
	case lostApprovals == 0:
		return 0
	case expiredHolds >= maxExpiredHolds:
		return untilAnswer
	}
	return holdTime
}

// Answered puts an approved change back in the line while its run starts again.
func (l Line) Answered(number int, sha string, now int64) Line {
	return l.write(number, sha, now, func(c *LineChange) { c.Until, c.HoldUntil = now+runLease, 0 })
}
