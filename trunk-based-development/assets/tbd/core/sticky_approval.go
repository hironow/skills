package core

import (
	"slices"
	"time"
)

// ApprovalLife is how long an approval counts after somebody wrote it.
const ApprovalLife = 24 * time.Hour

// WhyApprovalDoesNotStick says why the approval of one commit does not count for the wanted one. It is empty when it does.
// Commits are compared by their content. since has the contents below the wanted commit that are not below the approved
// one, and missing has those below the approved commit that are not below the wanted one.
func WhyApprovalDoesNotStick(approved, wanted, since, missing []string) string {
	if len(wanted) != 1 || !slices.Equal(approved, wanted) {
		return "中身が違う"
	}
	if slices.Contains(since, wanted[0]) {
		return "同じ中身のコミットが、もう入っている"
	}
	left := slices.Clone(since)
	for _, below := range missing {
		i := slices.Index(left, below)
		if i < 0 {
			return "承認した時に下にあったコミットが、抜けている"
		}
		left = slices.Delete(left, i, i+1)
	}
	return ""
}
