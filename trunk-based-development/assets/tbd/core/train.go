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

// AsksForDesignation reports whether this run asks people to designate c. Only one run of a commit does, when the line tells which.
func (l Line) AsksForDesignation(run int64, c LineChange, trunk string) bool {
	return (c.PassedIn == run || c.PassedIn == 0) && l.CanBeDesignated(c, trunk)
}

// Join finds the change in the line, or puts it at the end. Only a change that waits may be submitted. It gets a new number when its patch
// changed, when its submission is not in the queue any more, and when that waits for a person and the change has other messages now.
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

// Stack records the submission of a change that waits, behind all others, and ends the lease. The old number of a returned change that has
// a new one goes now and not in Join: the terminal can die before the change is in the queue.
func (l Line) Stack(number int, s Submission) Line {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == "" })
	if i < 0 {
		return l
	}
	waited := l.Changes[i]
	c := LineChange{Number: number, Patch: waited.Patch, Since: waited.Since}
	c.SHA, c.Base, c.Wording, c.Alone, c.Unwatched, c.Urgent = s.SHA, s.Base, s.Wording, s.Alone, s.Unwatched, s.Urgent
	l.Changes, l.Lease = slices.Delete(slices.Clone(l.Changes), i, i+1), nil
	if waited.Reason == "" {
		l = l.forgetReturned(c)
	}
	l.Changes = append(l.Changes, c)
	return l.sayOf(number, "queue に出した")
}

// Report records how the run of a submission ended, or with an empty result that it starts again.
func (l Line) Report(number int, sha string, result Result, failedChecks ...string) Line {
	return l.write(number, sha, result.words(), func(c *LineChange) { c.report(result, failedChecks) })
}

func (c *LineChange) report(result Result, failedChecks []string) {
	c.Result, c.FailedChecks, c.AwaitingApproval, c.StoppedIn = result, failedChecks, nil, nil
	c.Unwatched = c.Unwatched || c.WaitsForPerson()
}

// Ask records that the run of c stopped because people have to approve commits.
func (l Line) Ask(c LineChange, plans []ApprovalPlan) Line {
	return l.write(c.Number, c.SHA, ResultAsked.words(), func(c *LineChange) {
		c.report(ResultAsked, nil)
		for _, p := range plans {
			c.AwaitingApproval = append(c.AwaitingApproval, p.SHA)
		}
		slices.Sort(c.AwaitingApproval)
	})
}

// Stop records that an attempt of the run of c stopped without a result, and that its author was told so.
func (l Line) Stop(c LineChange, in RunAttempt) Line {
	l = l.Report(c.Number, c.SHA, ResultNone)
	return l.write(c.Number, c.SHA, ResultNone.words(), func(c *LineChange) { c.StoppedIn = &in })
}

// Pass records that c passed in run, unless another run told that before. The number of the run also keeps two runs that write at the
// same moment from writing the same commit: then both would believe that they were first.
func (l Line) Pass(c LineChange, run int64) Line {
	if known, _ := l.Fate(c); known.SHA == c.SHA && known.Result == ResultPassed && known.PassedIn != 0 {
		return l
	}
	return l.write(c.Number, c.SHA, ResultPassed.words(), func(c *LineChange) {
		c.Result, c.FailedChecks, c.AwaitingApproval, c.PassedIn, c.StoppedIn = ResultPassed, nil, nil, run, nil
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
// submissions whose queue branch exists. What is next to land goes first: a new base for the others would be wrong after it.
func (l Line) Settle(trunk string, queued []string) Move {
	if i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.SHA != "" && (c.Withdrawn || !c.queued(queued)) }); i >= 0 {
		return l.leave(MoveWithdraw, l.Changes[i], MoveWithdraw.words(), queued)
	}
	if l.Freeze != nil {
		return l.settleFrozen(trunk, queued)
	}
	below := LineChange{SHA: trunk}
	for i, c := range l.Train() {
		switch {
		case c.Base != below.SHA:
			return Move{Kind: MoveRestack, Change: c, Onto: below.SHA, Below: below.Number}
		case i == 0:
			if kind := l.verdict(c); kind != "" {
				return l.take(kind, c, queued)
			}
		}
		below = c
	}
	return l.settleAlone(below, trunk, queued)
}

// settleAlone returns the next move for a submission that nothing is below. last is the end of the train.
func (l Line) settleAlone(last LineChange, trunk string, queued []string) Move {
	for _, c := range l.Changes {
		switch {
		case c.SHA == "" || !c.Alone || c.Result == "" || c.WaitsForPerson():
			continue
		case c.Base != trunk, c.Result == ResultPassed && last.SHA != trunk:
			return Move{Kind: MoveRestack, Change: c, Onto: last.SHA, Below: last.Number}
		}
		if kind := l.verdict(c); kind != "" {
			return l.take(kind, c, queued)
		}
	}
	return Move{}
}

// settleFrozen returns the next move during a freeze. What does not wait for its end goes alone on the trunk: nobody can designate
// it on top of a change that waits.
func (l Line) settleFrozen(trunk string, queued []string) Move {
	for _, c := range l.Changes {
		if c.SHA == "" || c.Base != trunk || c.WaitsForPerson() {
			continue
		}
		if kind := l.verdict(c); kind != "" {
			return l.take(kind, c, queued)
		}
	}
	for _, c := range l.Changes {
		if c.SHA != "" && c.Base != trunk && !c.WaitsForPerson() && !l.waitsForUnfreeze(c) && (!c.Alone || c.Result != "") {
			return Move{Kind: MoveRestack, Change: c, Onto: trunk, Alone: true}
		}
	}
	return Move{}
}

// waitsForUnfreeze reports whether a change does not go on before the freeze ends.
func (l Line) waitsForUnfreeze(c LineChange) bool { return !c.Urgent && l.WhyFrozen(c.SHA) != "" }

// verdict says what the result of a submission on the trunk means for it.
func (l Line) verdict(c LineChange) MoveKind {
	switch {
	case c.Result == ResultFailed:
		return MoveReject
	case c.Result == ResultNone, c.Result == ResultAsked:
		return MoveSetAside
	case c.Result != ResultPassed, l.WhyFrozen(c.SHA) != "":
		return ""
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
		return MoveReturn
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

// take makes a move that does not need a new commit.
func (l Line) take(kind MoveKind, c LineChange, queued []string) Move {
	if kind == MoveSetAside {
		aside := c
		aside.Alone, aside.Unwatched = true, true
		return l.leave(kind, c, kind.words(), queued, aside)
	}
	return l.leave(kind, c, kind.words(), queued)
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
