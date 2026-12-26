package core

import (
	"fmt"
	"regexp"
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

	StateLanded   State = "landed"
	StateRejected State = "rejected"
	// StateWithdrawn is also that of a change whose commit never got into the queue.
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
	// AwaitingApproval are the commits that a person has to approve before the change goes on.
	AwaitingApproval []string `json:"awaitingApproval,omitempty"`
	// RevertedBy is the commit that undid the last commit of a change that landed.
	RevertedBy string `json:"revertedBy,omitempty"`
	Says       string `json:"says"`
}

// String has the SHA before the text, which ends with what to run: the SHA is no argument of that.
func (s ChangeStatus) String() string {
	name := "変更 " + strconv.Itoa(s.Number)
	if s.SHA != "" {
		name += "（" + s.SHA + "）"
	}
	return name + ": " + s.Says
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
		return c.status(StateReturned, fmt.Sprintf("出した人に差し戻した（%s）。もう一度 tbd land を実行する。済んだ変更か、やめる変更なら、tbd withdraw %d で消す", c.WhyReturned(), c.Number))
	case c.SHA == "":
		// A terminal that waits for its turn does not write that into the line.
		return c.status(StateWaiting, "queue に出す途中。何分もこのままなら、出した端末が止まっている。入れるなら、もう一度 tbd land を実行する")
	case c.Result == ResultAsked && len(c.AwaitingApproval) == 0:
		// GitHub did not start the run again after the last approval, or an older tbd wrote no list.
		return c.status(StateNeedsPerson, "人を待つ。することは、コミットが指す issue の最後の依頼か知らせにある")
	case c.Result == ResultAsked:
		s := c.status(StateNeedsPerson, "人の承認を待つ。依頼は、コミットが指す issue にある")
		s.AwaitingApproval = c.AwaitingApproval
		return s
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

// Ended tells how a change left the line. c is the change as the line had it last, and past are the earlier lines with the newest first.
// shallow means that the clone lacks a part of the history of the trunk.
func (l Line) Ended(c LineChange, past []Line, onTrunk, shallow bool, reverts Reverts) ChangeStatus {
	if c.SHA != "" {
		c.Reason = "" // it says why a job restacked the change, and that is over
	}
	by := reverts.By(c.SHA)
	switch {
	case onTrunk && by != "":
		// The commits stay in the history of the trunk, so a rebase drops them: only a revert of the revert brings them back.
		s := c.status(StateLanded, "trunk に入った後、最後のコミットが取り消された（revert: "+shortSHA(by)+"）。まだ入れ直していなければ、取り消された分を git revert で戻し、直してから tbd land を実行する")
		s.RevertedBy = by
		return s
	case onTrunk:
		return c.status(StateLanded, "trunk に入った")
	case c.Withdrawn:
		return c.status(StateWithdrawn, "取り下げた")
	case c.Result == ResultFailed:
		return c.status(StateRejected, c.whyFailed()+"。trunk には入っていない。run は、コミットへのコメントか、Actions の tbd-queue で見る。直して、もう一度 tbd land を実行する")
	case c.SHA == "" && c.Reason != "":
		return c.status(StateReturned, "出した人に差し戻した（"+c.WhyReturned()+"）後、"+l.afterReturn(c, past))
	case c.SHA == "":
		return c.status(StateWithdrawn, "queue に出ないまま、列から外れた。入れるなら、もう一度 tbd land を実行する")
	case shallow:
		return c.status(StateUnknown, "この clone は履歴が浅いので、trunk に入ったか分からない。git fetch --unshallow の後にもう一度見る")
	default:
		return c.status(StateWithdrawn, "取り下げられた")
	}
}

// afterReturn says why a returned change is not in the line any more. It came back with a new number when the step that took it out submitted
// a change that fits.
func (l Line) afterReturn(c LineChange, past []Line) string {
	after := l
	for _, before := range past {
		if _, fate := before.Fate(c); fate != FateReturned {
			after = before
			continue
		}
		i := slices.IndexFunc(after.Changes, func(o LineChange) bool {
			return o.SHA != "" && c.comesBackAs(o) && !slices.ContainsFunc(before.Changes, func(b LineChange) bool { return b.Number == o.Number && b.SHA != "" })
		})
		if i >= 0 {
			return fmt.Sprintf("変更 %d として出し直した", after.Changes[i].Number)
		}
		break
	}
	return fmt.Sprintf("取り下げられたか、%d 日たったので、列から外れた", forgetAfter/(24*60*60))
}

// Reverts are the commits of the trunk that are undone now.
type Reverts []struct{ commit, by string }

// git revert and the automatic revert write it. RevertTargets also asks for their subject, which a person may have changed.
const patUndoes = `(?m)^This reverts commit ([0-9a-f]{7,40})`

// ReadReverts reads what git log -z --format=%H%n%B prints, with the newest commit first. A revert that is undone itself undoes nothing.
func ReadReverts(log string) Reverts {
	var reverts Reverts
	undoes := regexp.MustCompile(patUndoes)
	for entry := range strings.SplitSeq(log, "\x00") {
		by, message, _ := strings.Cut(entry, "\n")
		if reverts.By(by) != "" {
			continue
		}
		for _, match := range undoes.FindAllStringSubmatch(message, -1) {
			reverts = append(reverts, struct{ commit, by string }{match[1], by})
		}
	}
	return reverts
}

// By returns the commit that undid sha, or nothing. It is the oldest one that says so: a later commit can only quote it.
func (r Reverts) By(sha string) string {
	for _, revert := range slices.Backward(r) {
		if strings.HasPrefix(sha, revert.commit) {
			return revert.by
		}
	}
	return ""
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
