package core

import (
	"fmt"
	"slices"
	"strings"
)

// Reason says why a change was restacked, or returned to its author.
type Reason string

const (
	// ReasonTrunkMoved, ReasonBelowChanged and ReasonBehindTrain restack a change.
	ReasonTrunkMoved   Reason = "trunk-moved"
	ReasonBelowChanged Reason = "below-changed"
	// ReasonBehindTrain means that it passed on the trunk while others were on their way there.
	ReasonBehindTrain Reason = "behind-train"

	// ReasonConflictTrunk, ReasonConflictBelow, ReasonTrunkRed, ReasonPushRefused and ReasonNeedsSignature return it.
	ReasonConflictTrunk Reason = "conflict-trunk"
	ReasonConflictBelow Reason = "conflict-below"
	ReasonTrunkRed      Reason = "trunk-red"
	// ReasonPushRefused means that GitHub does not let a job push the commits, because they change a workflow for example.
	ReasonPushRefused    Reason = "push-refused"
	ReasonNeedsSignature Reason = "needs-signature"
)

func (r Reason) Words() string {
	switch r {
	case ReasonTrunkMoved:
		return "trunk が先に進んだ"
	case ReasonBelowChanged:
		return "下に積んだ変更が変わった"
	case ReasonBehindTrain:
		return "検査には通ったが、先に出たほかの変更が検査中"
	case ReasonConflictTrunk:
		return "trunk と衝突する"
	case ReasonConflictBelow:
		return "先に出たほかの変更と衝突する"
	case ReasonTrunkRed:
		return "trunk が赤い"
	case ReasonPushRefused:
		return "GitHub が、CI からの push を拒否した"
	case ReasonNeedsSignature:
		return "署名済みコミットが必須なので、出した人しか積み直せない"
	default:
		return string(r)
	}
}

// WhyRestacked says why the change of a MoveRestack needs a new base. knownBase means that its base is on the trunk.
func (m Move) WhyRestacked(trunk string, knownBase bool) Reason {
	switch onTrunk := m.Change.Base == trunk; {
	case onTrunk && m.Change.Alone:
		return ReasonBehindTrain
	case !onTrunk && knownBase:
		return ReasonTrunkMoved
	default:
		return ReasonBelowChanged
	}
}

// WhyConflicting says what the change of a MoveRestack conflicts with.
func (m Move) WhyConflicting(trunk string) (why Reason, detail string) {
	if m.Onto == trunk {
		return ReasonConflictTrunk, "trunk の " + trunk[:min(12, len(trunk))]
	}
	return ReasonConflictBelow, fmt.Sprintf("変更 %d", m.Below)
}

// WhyReturned tells people why a change was returned.
func (c LineChange) WhyReturned() string {
	if c.Detail == "" {
		return c.Reason.Words()
	}
	return c.Reason.Words() + ": " + c.Detail
}

// RefusedBranch returns the rule by which the remote refuses a branch of an atomic push. It returns nothing when the push failed for
// another reason, because it can work the next time then.
func RefusedBranch(output, branch string) string {
	for _, row := range ParseNonEmptyLines(output) {
		_, refused, _ := strings.Cut(row, "! [remote rejected]")
		_, why, _ := strings.Cut(refused, " -> "+branch+" (")
		if strings.Contains(why, "refusing to allow") || strings.Contains(why, "declined") {
			return strings.TrimSuffix(why, ")")
		}
	}
	return ""
}

// LacksWorkflowPermission reports whether GitHub refused a ref of a push because of the workflow files of its commit. A job may only
// push those that some branch has, and it cannot get the permission for others.
func LacksWorkflowPermission(output, ref string) bool {
	return strings.Contains(RefusedBranch(output, ref), "without `workflows` permission")
}

// Restack gives the change of a MoveRestack its new commit. A change that was alone goes behind all others. One that goes alone on the
// trunk stays urgent: nobody designated its new commit, and that has to come to the trunk each time before somebody can.
func (l Line) Restack(m Move, sha string, why Reason, byJob bool, queued []string) Move {
	c, what := m.Change, "積み直した（"+why.Words()+"）"
	c.SHA, c.Base, c.Alone, c.Result, c.FailedChecks, c.AwaitingApproval, c.Reason, c.Restacked = sha, m.Onto, m.Alone, "", nil, nil, why, byJob
	c.Urgent, c.PassedIn, c.StoppedIn = c.Urgent || m.Alone, 0, nil
	if m.Change.Alone && !m.Alone {
		m = l.leave(MoveRestack, m.Change, what, queued)
		m.Line.Changes = append(m.Line.Changes, c)
		return m
	}
	return l.leave(MoveRestack, m.Change, what, queued, c)
}

// Restacked returns the submissions that a job pushed and whose run did not tell anything yet.
func (l Line) Restacked() []LineChange {
	return slices.DeleteFunc(slices.Clone(l.Changes), func(c LineChange) bool { return !c.Restacked || !c.Unreported() || c.Withdrawn })
}

// LeftBranches is the move that deletes the queue branches of changes that have another commit now, or are not in the line any more.
// It keeps those of old, the line on OldLineRef.
func (l Line) LeftBranches(queued []string, old Line) Move {
	left := slices.DeleteFunc(slices.Clone(queued), func(name string) bool {
		n := ChangeNumber(name)
		is := func(c LineChange) bool { return c.Number == n && c.queued([]string{name}) }
		return n == 0 || n >= l.Next || slices.ContainsFunc(l.Changes, is) || slices.ContainsFunc(old.Changes, is)
	})
	return Move{Line: l.say("端末が残した枝を消した"), Branches: left}
}

// Return gives a change back to its author, who has to submit it again.
func (l Line) Return(c LineChange, why Reason, detail string, queued []string, now int64) Move {
	back := LineChange{Number: c.Number, Patch: c.Patch, Wording: c.Wording, Since: now, Reason: why, Detail: detail}
	return l.leave(MoveReturn, c, "出した人に差し戻した（"+why.Words()+"）", queued, back)
}

// comesBackAs reports whether c was returned and o can be the same change with another patch: when its author solved a conflict, the time of
// the author and the messages stay the same.
func (c LineChange) comesBackAs(o LineChange) bool {
	return c.SHA == "" && c.Reason != "" && c.Wording == o.Wording && c.writtenAt() == o.writtenAt()
}

// writtenAt is the end of the patch, which has the time of the author.
func (c LineChange) writtenAt() string { return c.Patch[strings.LastIndexByte(c.Patch, '@')+1:] }

// forgetReturned takes out the returned change that comes back as c, which has a new number. When two can be it, nobody knows which one, and
// both stay. c does not take over the number: if it is another change after all, a terminal that waits for that number would say that its
// change landed when c does. Without the number it says that the change was withdrawn, and keeps the commits.
func (l Line) forgetReturned(c LineChange) Line {
	i := slices.IndexFunc(l.Changes, func(o LineChange) bool { return o.comesBackAs(c) })
	if i < 0 || slices.ContainsFunc(l.Changes[i+1:], func(o LineChange) bool { return o.comesBackAs(c) }) {
		return l
	}
	before := l.Changes[i].Number
	l.Changes = slices.Delete(slices.Clone(l.Changes), i, i+1)
	return l.sayOf(before, fmt.Sprintf("変更 %d として出し直した", c.Number))
}
