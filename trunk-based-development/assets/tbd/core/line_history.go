package core

import "slices"

// LastKnown returns a change as past, the earlier lines with the newest first, had it last.
func LastKnown(past []Line, number int) (LineChange, bool) {
	for _, l := range past {
		if i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA != "" }); i >= 0 {
			return l.Changes[i], true
		}
	}
	return LineChange{}, false
}
