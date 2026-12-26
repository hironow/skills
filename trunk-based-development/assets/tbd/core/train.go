package core

import "slices"

// Result is how the run of a submission ended. It is empty while the run goes on.
type Result string

const (
	ResultPassed Result = "passed"
	ResultFailed Result = "failed"
	// ResultNone means that the run stopped before it could tell.
	ResultNone Result = "none"
	// ResultAsked means that the run waits for a person's approval.
	ResultAsked Result = "asked"
)

// Submission is what goes to the queue: the commits of a change on top of Base.
type Submission struct {
	SHA, Base string
	// Wording identifies the messages of the commits: Patch stays the same when only they change.
	Wording string
	// Alone is a submission that nobody goes on top of: the trunk is frozen, or a person has to approve it first.
	Alone bool
	// Unwatched means that no terminal waits for the result, and Urgent that it repairs an incident and does not wait for the end
	// of a freeze.
	Unwatched, Urgent bool
}

type MoveKind string

const (
	MoveLand     MoveKind = "land"
	MoveReject   MoveKind = "reject"
	MoveWithdraw MoveKind = "withdraw"
	// MoveDrop gives up a submission that can never land, because its base is not the trunk. The change is submitted again.
	MoveDrop MoveKind = "drop"
	// MoveRestack gives a submission a new base, because its base is not what it follows now.
	MoveRestack MoveKind = "restack"
	// MoveReturn gives a change back to its author, because it cannot be restacked.
	MoveReturn MoveKind = "return"
	// MoveSetAside takes a submission without a verdict off the train. It stays in the queue for a person.
	MoveSetAside MoveKind = "set aside"
)

// Move is one step that clears the line. Its zero value means that there is nothing to do.
type Move struct {
	Kind MoveKind
	// Change is the change that the move is about, as it was before.
	Change LineChange
	// Dropped lose their submission, because they are on top of Change or because their base is not the trunk.
	Dropped []LineChange
	// Onto is the commit that a MoveRestack puts the change on, Below is the number of the change that made it, and Alone is that of
	// the new Submission.
	Onto  string
	Below int
	Alone bool
	// Line is the line afterwards, and Branches are the queue branches that go away with it. A MoveRestack gets them from Restack.
	Line     Line
	Branches []string
}

// Train returns the submissions on top of each other, the next one to land first.
func (l Line) Train() []LineChange {
	return slices.DeleteFunc(slices.Clone(l.Changes), func(c LineChange) bool { return c.SHA == "" || c.Alone })
}

// Tail returns the commit that the next submission goes on top of. Nothing goes on top of a withdrawn one.
func (l Line) Tail(trunk string) string {
	tail := trunk
	for _, c := range l.Train() {
		if c.Withdrawn {
			break
		}
		tail = c.SHA
	}
	return tail
}

// Place is where a change that waits goes when it is submitted.
type Place struct {
	Onto  string
	Alone bool
	// Wait says what the change waits for when it may not be submitted now.
	Wait string
}

// Place says where head goes. During a freeze only repairs and designated commits are submitted.
func (l Line) Place(head, trunk string, needsPerson, urgent bool) Place {
	switch frozen := l.WhyFrozen(head); {
	case frozen != "" && !urgent:
		return Place{Wait: frozen + "。障害の直しなら tbd land --urgent で先に検査する"}
	case l.Freeze != nil, needsPerson:
		return Place{Onto: trunk, Alone: true}
	default:
		return Place{Onto: l.Tail(trunk)}
	}
}

// WaitsFor says what keeps a submission off the trunk after its run. It is empty when nothing does.
func (l Line) WaitsFor(number int) string {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number })
	if i < 0 || l.Changes[i].Result == "" {
		return ""
	}
	if frozen := l.WhyFrozen(l.Changes[i].SHA); frozen != "" {
		return frozen
	}
	var before []int
	for _, c := range l.Train() {
		if c.Number == number && before != nil {
			return "先に出した変更 " + joinNumbers(before) + " の結果"
		}
		before = append(before, c.Number)
	}
	return ""
}

// CanBeDesignated reports whether only the freeze keeps c off the trunk.
func (l Line) CanBeDesignated(c LineChange, trunk string) bool {
	return c.Result == ResultPassed && c.Base == trunk && l.WhyFrozen(c.SHA) != ""
}

// Join finds the change in the line, or puts it at the end. Only a change that waits may be submitted. It gets a new number when
// its submission is not in the queue any more, or waits for a person and has other messages now.
func (l Line) Join(patch, wording string, queued []string, now int64) (Line, LineChange, JoinOutcome) {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Patch == patch && !c.Withdrawn })
	if i >= 0 && l.Changes[i].SHA != "" && (!l.Changes[i].queued(queued) || l.Changes[i].Wording != wording && l.Changes[i].WaitsForPerson()) {
		l, _ = l.Withdraw(l.Changes[i].Number)
		i = -1
	}
	switch {
	case i < 0:
		l.Changes = slices.DeleteFunc(slices.Clone(l.Changes), func(c LineChange) bool { return c.SHA == "" && now >= c.Since+forgetAfter })
		c := LineChange{Number: l.Next, Patch: patch, Since: now}
		l.Changes = append(l.Changes, c)
		l.Next++
		return l, c, JoinWaiting
	case l.Changes[i].SHA == "":
		return l, l.Changes[i], JoinWaiting
	case l.Changes[i].Wording == wording:
		return l, l.Changes[i], JoinFoundRun
	default:
		return l, l.Changes[i], JoinTaken
	}
}

// Renumbered reports whether the change had another number before. That one was withdrawn.
func (c LineChange) Renumbered(before int) bool { return before != 0 && before != c.Number }

// Withdraw marks a submission so that it never lands, and forgets a change without one. It reports false when the line does not
// have the change.
func (l Line) Withdraw(number int) (Line, bool) {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && !c.Withdrawn })
	if i < 0 {
		return l, false
	}
	l.Changes = slices.Clone(l.Changes)
	l.Changes[i].Withdrawn = true
	l.Changes = slices.DeleteFunc(l.Changes, func(c LineChange) bool { return c.Withdrawn && c.SHA == "" })
	return l.sayOf(number, "取り下げる"), true
}

// Stack records the submission of a change that waits, behind all others, and ends the lease.
func (l Line) Stack(number int, s Submission) Line {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == "" })
	if i < 0 {
		return l
	}
	c := LineChange{Number: number, Patch: l.Changes[i].Patch, Since: l.Changes[i].Since}
	c.SHA, c.Base, c.Wording, c.Alone, c.Unwatched, c.Urgent = s.SHA, s.Base, s.Wording, s.Alone, s.Unwatched, s.Urgent
	l.Changes, l.Lease = append(slices.Delete(slices.Clone(l.Changes), i, i+1), c), nil
	return l.sayOf(number, "queue に出した")
}

// Report records how the run of a submission ended, or with an empty result that it starts again.
func (l Line) Report(number int, sha string, result Result, failedChecks ...string) Line {
	return l.write(number, sha, result.words(), func(c *LineChange) {
		c.Result, c.FailedChecks = result, failedChecks
		c.Unwatched = c.Unwatched || c.WaitsForPerson()
	})
}

// Restart records result for a run that starts again, or that could not. When a newer attempt has judged c already, that stays: the
// event that starts a run can come late.
func (l Line) Restart(c LineChange, result Result) (line Line, judged bool) {
	if known, _ := l.Fate(c); known.SHA == c.SHA && (known.Result == ResultPassed || known.Result == ResultFailed) {
		return l, true
	}
	return l.Report(c.Number, c.SHA, result), false
}

// Unwatch notes that no terminal waits for c any more, and tells what became of c meanwhile.
func (l Line) Unwatch(c LineChange) (Line, Fate) {
	_, fate := l.Fate(c)
	return l.write(c.Number, c.SHA, "端末は待っていない", func(c *LineChange) { c.Unwatched = true }), fate
}

// WaitsForPerson reports whether the submission stays in the queue until somebody approves it or starts its run again.
func (c LineChange) WaitsForPerson() bool {
	return c.Alone && (c.Result == ResultNone || c.Result == ResultAsked)
}

// Settle returns the next move that clears the line. trunk is the commit of the trunk, and queued has the names of the
// submissions whose queue branch exists.
func (l Line) Settle(trunk string, queued []string, now int64) Move {
	if i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.SHA != "" && (c.Withdrawn || !c.queued(queued)) }); i >= 0 {
		return l.move(MoveWithdraw, l.Changes[i], queued, now)
	}
	train := l.Train()
	for _, c := range l.Changes {
		if c.SHA == "" || !c.Alone && c.Number != train[0].Number {
			continue
		}
		if kind := l.nextMove(c, trunk, len(train)); kind != "" {
			return l.move(kind, c, queued, now)
		}
	}
	return Move{}
}

// Drop gives up a submission that may not land although Settle says so.
func (l Line) Drop(c LineChange, queued []string, now int64) Move {
	return l.move(MoveDrop, c, queued, now)
}

// nextMove says what is to be done with a submission that nothing is below. inTrain is the length of the train.
func (l Line) nextMove(c LineChange, trunk string, inTrain int) MoveKind {
	designated := l.Freeze != nil && l.WhyFrozen(c.SHA) == ""
	switch {
	case c.WaitsForPerson(), c.Alone && c.Result == "":
		return ""
	case c.Base != trunk:
		return MoveDrop
	case c.Result == ResultFailed:
		return MoveReject
	case c.Result == ResultNone, c.Result == ResultAsked:
		return MoveSetAside
	case c.Result != ResultPassed, l.Freeze != nil && !designated:
		return ""
	case c.Alone && !designated && inTrain > 0:
		return MoveDrop
	default:
		return MoveLand
	}
}

// MoveUnnumbered says what to do with a commit that passed and has no place in the line. It goes before all that have one. onTop
// means that it follows the end of the trunk, and red that the trunk is red and the commit does not repair it.
func (l Line) MoveUnnumbered(sha string, queued, onTop, red bool) MoveKind {
	switch {
	case !queued:
		return MoveWithdraw
	case !onTop:
		return MoveDrop
	case red:
		return MoveSetAside
	case l.WhyFrozen(sha) != "":
		return ""
	default:
		return MoveLand
	}
}

// FreesUnnumbered reports whether c has no place in the line and no freeze stops it any more.
func (l Line) FreesUnnumbered(c LineChange) bool { return c.Number == 0 && l.WhyFrozen(c.SHA) == "" }

// move takes c off the train together with everything on top of it.
func (l Line) move(kind MoveKind, c LineChange, queued []string, now int64) Move {
	m := Move{Kind: kind, Change: c, Line: l.sayOf(c.Number, kind.words())}
	m.Line.Changes = nil
	var gone []string
	for _, o := range l.Changes {
		switch {
		case o.Number == c.Number:
			if kind != MoveLand {
				gone = append(gone, o.SHA)
			}
			m.take(kind, o, queued, now)
		case o.SHA != "" && slices.Contains(gone, o.Base):
			gone = append(gone, o.SHA)
			m.take(MoveDrop, o, queued, now)
		default:
			m.Line.Changes = append(m.Line.Changes, o)
		}
	}
	return m
}

func (m *Move) take(kind MoveKind, c LineChange, queued []string, now int64) {
	if !c.queued(queued) {
		return
	}
	switch kind {
	case MoveSetAside:
		c.Alone, c.Unwatched = true, true
		m.Line.Changes = append(m.Line.Changes, c)
		return
	case MoveDrop:
		m.Dropped = append(m.Dropped, c)
		m.Line.Changes = append(m.Line.Changes, LineChange{Number: c.Number, Patch: c.Patch, Since: now})
	}
	m.Branches = append(m.Branches, SubmissionName(c.Number, c.SHA))
}

// leave takes the submission of c out of the queue, and puts what stays of c in its place.
func (l Line) leave(kind MoveKind, c LineChange, what string, queued []string, stays ...LineChange) Move {
	i := slices.IndexFunc(l.Changes, func(o LineChange) bool { return o.Number == c.Number })
	l.Changes = slices.Replace(slices.Clone(l.Changes), i, i+1, stays...)
	m := Move{Kind: kind, Change: c, Line: l.sayOf(c.Number, what)}
	if c.queued(queued) && !slices.ContainsFunc(stays, func(o LineChange) bool { return o.SHA == c.SHA }) {
		m.Branches = []string{SubmissionName(c.Number, c.SHA)}
	}
	return m
}

// Fate is what became of a submission.
type Fate int

const (
	FateWaits Fate = iota
	// FateNeedsPerson means that it stays in the queue until somebody approves it or starts its run again.
	FateNeedsPerson
	// FateRestacked means that it has another commit now.
	FateRestacked
	// FateReturned means that the change has to be submitted again.
	FateReturned
	// FateGone means that the change landed, was rejected, or was withdrawn.
	FateGone
	// FateWithdrawn means that it is marked as withdrawn.
	FateWithdrawn
)

// Queues reports whether c is a submission that can still land. The line does not know commits without a number.
func (l Line) Queues(c LineChange) bool {
	_, fate := l.Fate(c)
	return c.Number == 0 || fate == FateWaits || fate == FateNeedsPerson
}

// Fate returns the change as the line knows it now, and what became of the submission s.
func (l Line) Fate(s LineChange) (LineChange, Fate) {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == s.Number })
	switch {
	case i < 0:
		return s, FateGone
	case l.Changes[i].SHA == "":
		return l.Changes[i], FateReturned
	case l.Changes[i].SHA != s.SHA:
		return l.Changes[i], FateRestacked
	case l.Changes[i].Withdrawn:
		return l.Changes[i], FateWithdrawn
	case l.Changes[i].WaitsForPerson():
		return l.Changes[i], FateNeedsPerson
	default:
		return l.Changes[i], FateWaits
	}
}

// Unreported reports whether c was submitted and has no result yet.
func (c LineChange) Unreported() bool { return c.SHA != "" && c.Result == "" }

// Unreported returns the submissions without a result that keep s from landing: s and the first one of the train. s can be a
// change that waits to be submitted.
func (l Line) Unreported(s LineChange) []LineChange {
	keep := []LineChange{s}
	if train := l.Train(); len(train) > 0 && train[0].Number != s.Number {
		keep = append(keep, train[0])
	}
	return slices.DeleteFunc(keep, func(c LineChange) bool { return !c.Unreported() })
}

// Ending says why tbd land stops to wait for a submission that is not on the trunk.
type Ending int

const (
	EndRejected Ending = iota
	EndWithdrawn
	// EndUnread means that GitHub does not tell what happened to its run.
	EndUnread
	// EndAsked, EndAskedStopped, EndNoRun, EndOverdue and EndNoResult keep the submission in the queue: a person approves it, starts
	// its run again after that, or finds out why there is no run, no result of the external check, or no result of the run.
	EndAsked
	EndAskedStopped
	EndNoRun
	EndOverdue
	EndNoResult
)

// WhyGone is the Ending of a submission that left the line. hadItsTurn means that everything below it landed: before that nobody
// rejects it. GitHub keeps no logs of jobs that were cancelled before they began.
func WhyGone(c LineChange, hadItsTurn bool, run FailedRun, conclusion string) Ending {
	switch {
	case !hadItsTurn, c.Withdrawn:
		return EndWithdrawn
	case c.Result == ResultFailed, run.Rejected():
		return EndRejected
	case len(run.Unread) > 0 && conclusion != "cancelled":
		return EndUnread
	default:
		return EndWithdrawn
	}
}

// WhyStopped is the Ending of a submission that waits for a person. unread means that GitHub does not answer about the run.
func WhyStopped(result Result, run FailedRun, runID int64, unread bool) Ending {
	switch {
	case result == ResultAsked && !unread && ReasonToWait(run.Jobs) != WaitsForApproval:
		return EndAskedStopped
	case result == ResultAsked:
		return EndAsked
	case unread:
		return EndUnread
	case runID == 0:
		return EndNoRun
	case ReasonToWait(run.Jobs) == WaitsForResult:
		return EndOverdue
	default:
		return EndNoResult
	}
}
