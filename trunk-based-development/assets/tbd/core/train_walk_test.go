package core

import (
	"fmt"
	"math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- a walk needs a seed so that it can be repeated
	"slices"
	"testing"
)

// TestRandomTrainWalks plays glossary/Spec/tbd_merge_train.qnt with the functions tbd runs, and with submissions that are alone.
func TestRandomTrainWalks(t *testing.T) {
	var landed, urgent, restacked, returned int
	for seed := range uint64(2000) {
		w := trainWalk{t: t, rng: rand.New(rand.NewPCG(seed, 2)), line: NewLine(), trunk: "0", below: map[string]string{}, by: map[string]int{}}
		w.play()
		landed, urgent, restacked, returned = landed+w.landed, urgent+w.urgent, restacked+w.restacked, returned+w.returned
	}
	if landed < 4000 || urgent < 500 || restacked < 2000 || returned < 100 {
		t.Fatalf("only %d changes landed, %d of them during a freeze, %d got a new base, %d were returned: the walks prove too little", landed, urgent, restacked, returned)
	}
}

type walkedSubmission struct {
	number                         int
	sha                            string
	bad, needsApproval, approved   bool
	urgent, withdrawn, gone, asked bool
	// solved is how many conflicts its author solved by changing the commit.
	solved int
}

type trainWalk struct {
	t       *testing.T
	rng     *rand.Rand
	line    Line
	trunk   string
	queued  []string
	changes [6]walkedSubmission
	// below has the commit under each commit, and by the change that made it.
	below                        map[string]string
	by                           map[string]int
	jobs, commands, made, landed int
	urgent, restacked, returned  int
}

func (w *trainWalk) play() {
	for i := range w.changes {
		w.changes[i] = walkedSubmission{bad: w.rng.IntN(5) == 0, needsApproval: w.rng.IntN(4) == 0, urgent: w.rng.IntN(3) == 0}
	}
	for range 150 {
		w.step(w.rng.IntN(len(w.changes)), w.rng.IntN(40))
		for _, c := range w.line.Changes {
			if (c.Result == ResultAsked) != slices.Equal(c.AwaitingApproval, []string{c.SHA}) {
				w.t.Fatalf("%+v lists the wrong commits", c)
			}
		}
	}
	w.drain()
	for _, c := range w.line.Changes {
		if c.SHA != "" && !c.WaitsForPerson() && !w.line.waitsForUnfreeze(c) && !w.line.CanBeDesignated(c, w.trunk) {
			w.t.Fatalf("during the freeze nobody clears %+v on trunk %s", c, w.trunk)
		}
	}
	w.command(VerbUnfreeze, "")
	w.drain()
	for _, c := range w.line.Changes {
		if c.SHA != "" && !c.WaitsForPerson() {
			w.t.Fatalf("nobody clears %+v on trunk %s", c, w.trunk)
		}
		if c.SHA == "" && c.Reason == "" {
			w.t.Fatalf("nobody knows why %+v is not in the queue", c)
		}
		if !slices.ContainsFunc(w.changes[:], func(o walkedSubmission) bool { return o.number == c.Number }) {
			w.t.Fatalf("the change has another number now, and %+v stays", c)
		}
	}
	for _, c := range w.changes {
		if c.sha != "" && !c.bad && !c.needsApproval && !c.withdrawn && c.sha != "landed" && !w.waitsForSomebody(c.number) {
			w.t.Fatalf("change %d is good, and did not land: %+v", c.number, w.line.Changes)
		}
	}
}

// drain ends every run and lets the jobs clear the line.
func (w *trainWalk) drain() {
	for w.jobs > 0 || slices.ContainsFunc(w.line.Changes, func(c LineChange) bool { return c.SHA != "" && c.Result == "" }) {
		for i := range w.changes {
			w.runEnds(i, false)
		}
		w.settle()
	}
}

// waitsForSomebody reports whether the change was returned, or its run stopped without a result.
func (w *trainWalk) waitsForSomebody(number int) bool {
	return slices.ContainsFunc(w.line.Changes, func(c LineChange) bool {
		return c.Number == number && (c.SHA == "" || c.WaitsForPerson())
	})
}

func (w *trainWalk) step(i, dice int) {
	c := &w.changes[i]
	switch {
	case dice < 8:
		w.submit(i)
	case dice < 18:
		w.runEnds(i, w.rng.IntN(12) == 0)
	case dice < 20:
		if c.asked {
			c.approved, c.asked = true, false
			w.line = w.line.Report(c.number, c.sha, "")
		}
	case dice == 20:
		j := slices.Index(w.queued, SubmissionName(c.number, c.sha))
		switch line, found := w.line.Withdraw(c.number); {
		case w.rng.IntN(2) == 0 && found:
			w.line, c.withdrawn = line, true
		case j >= 0 && c.sha != "":
			w.queued, c.withdrawn = slices.Delete(w.queued, j, j+1), true
			w.jobs++
		}
	case dice == 21 && w.rng.IntN(4) == 0:
		w.trunk = w.commit(w.trunk, -1)
		w.jobs++
	case dice == 22:
		w.command(VerbFreeze, "")
	case dice == 23:
		w.command(VerbUnfreeze, "")
	case dice < 27 && c.sha != "":
		w.command(VerbDesignate, c.sha)
	case dice > 30:
		w.settle()
	}
}

func (w *trainWalk) command(verb, sha string) {
	w.commands++
	w.line = w.line.Obey([]FreezeCommand{{ID: int64(w.commands), Issue: 1, Verb: verb, SHA: sha}})
	w.jobs++
}

// commit makes a commit of change i on top of base.
func (w *trainWalk) commit(base string, i int) string {
	w.made++
	sha := fmt.Sprintf("%012d%028d", w.made, 0)
	w.below[sha], w.by[sha] = base, i
	return sha
}

func (w *trainWalk) submit(i int) {
	c := &w.changes[i]
	if c.gone || c.withdrawn || w.line.Freeze != nil && !c.urgent {
		return
	}
	line, entry, outcome := w.line.Join(fmt.Sprintf("%d.%d@%d", i, c.solved, i), "", w.queued, start)
	if outcome != JoinWaiting {
		return
	}
	s := Submission{Base: line.Tail(w.trunk), Alone: w.line.Freeze != nil || c.needsApproval && !c.approved, Urgent: c.urgent}
	if s.Alone {
		s.Base = w.trunk
	}
	s.SHA = w.commit(s.Base, i)
	c.number, c.sha, c.asked = entry.Number, s.SHA, false
	w.line, w.queued = line.Stack(entry.Number, s), append(w.queued, SubmissionName(entry.Number, s.SHA))
}

func (w *trainWalk) runEnds(i int, dies bool) {
	c := &w.changes[i]
	at := slices.IndexFunc(w.line.Changes, func(l LineChange) bool { return l.SHA == c.sha && c.sha != "" })
	if at < 0 || w.line.Changes[at].Result != "" {
		return
	}
	result := ResultPassed
	switch {
	case dies:
		result = ResultNone
	case w.contains(c.sha, func(j int) bool { return j >= 0 && w.changes[j].bad }):
		result = ResultFailed
	case c.needsApproval && !c.approved:
		c.asked = true
		w.line = w.line.Ask(w.line.Changes[at], []ApprovalPlan{{SHA: c.sha}})
		w.jobs++
		return
	}
	w.line = w.line.Report(c.number, c.sha, result)
	w.jobs++
}

func (w *trainWalk) contains(sha string, is func(int) bool) bool {
	for ; sha != "0"; sha = w.below[sha] {
		if is(w.by[sha]) {
			return true
		}
	}
	return false
}

// settle lets one job clear the line until nothing is left to do.
func (w *trainWalk) settle() {
	if w.jobs == 0 {
		return
	}
	w.jobs--
	for {
		m := w.line.Settle(w.trunk, w.queued)
		if m.Kind == "" {
			return
		}
		c := &w.changes[slices.IndexFunc(w.changes[:], func(c walkedSubmission) bool { return c.number == m.Change.Number })]
		switch m.Kind {
		case MoveLand:
			w.land(m.Change, c)
		case MoveReject:
			if !c.bad {
				w.t.Fatalf("change %d is rejected for the fault of another one", c.number)
			}
			c.gone = true
		case MoveWithdraw:
			c.gone = true
		case MoveRestack:
			m = w.restack(m, c)
		case MoveReturn, MoveSetAside:
		}
		w.line = m.Line
		w.queued = slices.DeleteFunc(w.queued, func(name string) bool { return slices.Contains(m.Branches, name) })
		for j := range w.changes {
			o := &w.changes[j]
			if _, fate := w.line.Fate(LineChange{Number: o.number, SHA: o.sha}); o.sha != "" && (fate == FateGone || fate == FateWithdrawn) {
				if !o.gone && !o.withdrawn {
					w.t.Fatalf("change %d is lost in %+v", o.number, m)
				}
				o.gone = true
			}
		}
	}
}

// restack puts the change on its new base, or finds a conflict.
func (w *trainWalk) restack(m Move, c *walkedSubmission) Move {
	if w.rng.IntN(20) == 0 {
		w.returned++
		c.asked = false
		c.solved += w.rng.IntN(2)
		return w.line.Return(m.Change, ReasonConflictBelow, "", w.queued, start)
	}
	if w.line.WhyFrozen(m.Change.SHA) != "" && !m.Change.Urgent {
		w.t.Fatalf("change %d gets a new base during a freeze", c.number)
	}
	w.restacked++
	c.sha = w.commit(m.Onto, w.by[m.Change.SHA])
	w.queued = append(w.queued, SubmissionName(c.number, c.sha))
	return w.line.Restack(m, c.sha, ReasonTrunkMoved, true, w.queued)
}

func (w *trainWalk) land(entry LineChange, c *walkedSubmission) {
	switch {
	case w.below[entry.SHA] != w.trunk:
		w.t.Fatalf("%s lands on %s, not on the trunk %s", entry.SHA, w.below[entry.SHA], w.trunk)
	case w.contains(entry.SHA, func(j int) bool {
		return j >= 0 && (w.changes[j].bad || w.changes[j].withdrawn && w.changes[j].sha != "landed")
	}):
		w.t.Fatalf("change %d lands with a bad or withdrawn one", c.number)
	case c.needsApproval && !c.approved:
		w.t.Fatalf("change %d lands without an approval", c.number)
	case w.line.WhyFrozen(entry.SHA) != "":
		w.t.Fatalf("change %d lands during a freeze", c.number)
	}
	if w.line.Freeze != nil {
		w.urgent++
	}
	w.trunk, c.sha, c.gone = entry.SHA, "landed", true
	w.landed++
}
