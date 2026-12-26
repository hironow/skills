package core

import (
	"slices"
	"strconv"
	"strings"
)

// State is where a change is in the line, or how it left the line.
type State string

const (
	StateWaiting     State = "waiting"
	StateChecking    State = "checking"
	StatePassed      State = "passed"
	StateFailed      State = "failed"
	StateNeedsPerson State = "needs-person"
	StateReturned    State = "returned"

	StateLanded    State = "landed"
	StateRejected  State = "rejected"
	StateWithdrawn State = "withdrawn"
	// StateUnknown means that the clone lacks the history that tells whether the change landed.
	StateUnknown State = "unknown"
)

// ChangeStatus is what tbd status tells about a change. Says is for people.
type ChangeStatus struct {
	Number       int      `json:"number"`
	State        State    `json:"state"`
	SHA          string   `json:"sha,omitempty"`
	Reason       Reason   `json:"reason,omitempty"`
	FailedChecks []string `json:"failedChecks,omitempty"`
	Says         string   `json:"says"`
}

func (c LineChange) status(state State, says string) ChangeStatus {
	return ChangeStatus{Number: c.Number, State: state, SHA: c.SHA, Reason: c.Reason, FailedChecks: c.FailedChecks, Says: says}
}

// Status tells about a change in the line. trunk is the commit of the trunk.
func (l Line) Status(c LineChange, trunk string) ChangeStatus {
	const job = "CI の job"
	next, restack := FirstNonEmpty(l.WaitsFor(c.Number), job), job
	if l.waitsForUnfreeze(c) {
		restack = l.WhyFrozen(c.SHA)
	}
	switch {
	case c.Withdrawn:
		return c.status(StateWithdrawn, "取り下げた。次に動く job が queue から外す")
	case c.SHA == "" && c.Reason != "":
		return c.status(StateReturned, "出した人に差し戻した（"+c.WhyReturned()+"）。もう一度 tbd land を実行する")
	case c.SHA == "":
		return c.status(StateWaiting, "queue に出る順番を待っている")
	case c.Result == ResultAsked:
		return c.status(StateNeedsPerson, "人の承認を待つ。依頼は、コミットが指す issue にある")
	case c.Result == ResultNone:
		return c.status(StateNeedsPerson, "検査が結果を出さずに止まった。人が原因を確かめて、run をやり直す")
	case c.Result == ResultFailed && slices.Equal(c.FailedChecks, []string{VerifyCheckContext}) && l.hasOldBase(c, trunk):
		// No other job failed. This one refuses a commit also when nothing but the trunk moved.
		return c.status(StateWaiting, c.whyFailed()+"が、土台（trunk か、下に積んだ変更）が変わったので、積み直して検査し直す。次を待つ: "+restack)
	case c.Result == ResultFailed:
		return c.status(StateFailed, c.whyFailed()+"。次を待つ: "+next)
	case c.Result == ResultPassed:
		return c.status(StatePassed, "検査に通った。次を待つ: "+next)
	case c.Reason != "":
		return c.status(StateChecking, "検査中（積み直した: "+c.Reason.Words()+"）")
	default:
		return c.status(StateChecking, "検査中")
	}
}

// hasOldBase reports whether Settle gives c another base before it uses the result of c.
func (l Line) hasOldBase(c LineChange, trunk string) bool {
	if c.Alone {
		return c.Base != trunk
	}
	below := trunk
	for _, o := range l.Train() {
		if o.Base != below {
			return true
		}
		if o.Number == c.Number {
			break
		}
		below = o.SHA
	}
	return false
}

// Ended tells how a change left the line. c is the change as the line had it last. shallow means that the clone lacks a part of
// the history of the trunk.
func (c LineChange) Ended(onTrunk, shallow bool) ChangeStatus {
	switch {
	case onTrunk:
		return c.status(StateLanded, "trunk に入った")
	case c.Withdrawn:
		return c.status(StateWithdrawn, "取り下げた")
	case c.Result == ResultFailed:
		return c.status(StateRejected, c.whyFailed()+"。trunk には入っていない")
	case c.SHA == "" && c.Reason != "":
		return c.status(StateReturned, "出した人に差し戻した（"+c.WhyReturned()+"）後、出し直されないまま列から外れた")
	case c.SHA != "" && shallow:
		return c.status(StateUnknown, "この clone は履歴が浅いので、trunk に入ったか分からない。git fetch --unshallow の後にもう一度見る")
	default:
		return c.status(StateWithdrawn, "取り下げられた")
	}
}

func (c LineChange) whyFailed() string {
	if len(c.FailedChecks) == 0 {
		return ResultFailed.words()
	}
	return ResultFailed.words() + "（" + strings.Join(c.FailedChecks, "、") + "）"
}

// minSHAPrefix is how much of a SHA git prints at least.
const minSHAPrefix = 7

// Named returns the change that a person names by its number, or by the beginning of the SHA of one of its submissions, and all
// changes for an empty name. past are the earlier lines with the newest first. Those in gone left the line, and are as they were last.
func (l Line) Named(name string, past []Line) (here, gone []LineChange) {
	var known []LineChange
	for _, before := range slices.Concat([]Line{l}, past) {
		known = append(known, before.Changes...)
	}
	number, err := strconv.Atoi(name)
	if err != nil || number >= l.Next {
		number = 0
		if i := slices.IndexFunc(known, func(c LineChange) bool { return strings.HasPrefix(c.SHA, name) }); i >= 0 && len(name) >= minSHAPrefix {
			number = known[i].Number
		}
	}
	for i, c := range known {
		is := func(o LineChange) bool { return o.Number == c.Number }
		switch {
		case name != "" && c.Number != number, slices.ContainsFunc(here, is), slices.ContainsFunc(gone, is):
		case i < len(l.Changes):
			here = append(here, c)
		default:
			gone = append(gone, c)
		}
	}
	slices.SortFunc(gone, func(a, b LineChange) int { return b.Number - a.Number })
	return here, gone
}
