package core

import (
	"math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- a walk needs a seed so that it can be repeated
	"slices"
	"strconv"
	"testing"
)

// TestRandomWalksKeepTheRulesOfTheModels plays the modules holding of glossary/Spec/tbd_order.qnt and serialized of
// tbd_freeze.qnt with the functions tbd runs.
func TestRandomWalksKeepTheRulesOfTheModels(t *testing.T) {
	var landed, urgent int
	for seed := range uint64(500) {
		w := lineWalk{t: t, rng: rand.New(rand.NewPCG(seed, 1)), line: NewLine(), now: start, changes: make([]walkedChange, 12)}
		w.play()
		landed, urgent = landed+w.landed, urgent+w.urgent
	}
	if landed < 4500 || urgent < 500 {
		t.Fatalf("only %d of 6000 changes landed, %d of them during a freeze: the walks prove too little", landed, urgent)
	}
}

type walkedChange struct {
	patch, sha, place       string
	number, base, lost      int
	needsApproval, approved bool
}

type lineWalk struct {
	t                              *testing.T
	rng                            *rand.Rand
	line                           Line
	now                            int64
	changes                        []walkedChange
	trunk, commits, landed, urgent int
	// comments are the commands so far. The rest is what they mean, without the line.
	comments   []FreezeCommand
	frozen     bool
	designated []string
}

func (w *lineWalk) queued() []string { return queuedSubmissions(w.line) }

func (w *lineWalk) play() {
	for i := range w.changes {
		w.changes[i] = walkedChange{patch: "p" + strconv.Itoa(i), needsApproval: w.rng.IntN(4) == 0}
	}
	for step := 0; step < 2000 && w.landed < len(w.changes); step++ {
		w.now += int64(w.rng.IntN(60))
		queued := w.queued()
		for i := range w.changes {
			if c := &w.changes[i]; c.place == "waiting" {
				w.line, c.number, _ = w.line.Join(c.patch, "", w.now, queued)
			} else {
				w.line = w.line.Renew(c.number, c.sha, w.now, queued)
			}
		}
		w.command()
		w.move(&w.changes[w.rng.IntN(len(w.changes))])
	}
	for _, c := range w.changes {
		earlier := 0
		for _, o := range w.changes {
			if o.needsApproval && o.number < c.number {
				earlier++
			}
		}
		if c.lost > 3+earlier+w.urgent {
			w.t.Fatalf("change %d lost %d approvals; %d earlier ones need one, %d were urgent", c.number, c.lost, earlier, w.urgent)
		}
	}
}

// command writes a comment now and then. tbd-approve comes later, with all comments up to some time and in any order.
func (w *lineWalk) command() {
	comment := FreezeCommand{ID: int64(len(w.comments) + 1), Issue: 1}
	switch n := w.rng.IntN(300); {
	case n == 0:
		comment.Verb = VerbFreeze
		if !w.frozen {
			w.frozen, w.designated = true, nil
		}
	case n < 4:
		comment.Verb, w.frozen = VerbUnfreeze, false
	case n < 24:
		comment.Verb, comment.SHA = VerbDesignate, w.changes[w.rng.IntN(len(w.changes))].sha
		w.designated = append(w.designated, comment.SHA)
	default:
		if n < 60 {
			w.read(w.rng.IntN(len(w.comments) + 1))
		}
		return
	}
	if comment.Verb != VerbDesignate || comment.SHA != "" {
		w.comments = append(w.comments, comment)
	}
}

func (w *lineWalk) read(comments int) {
	seen := slices.Clone(w.comments[:comments])
	w.rng.Shuffle(len(seen), func(i, j int) { seen[i], seen[j] = seen[j], seen[i] })
	w.line = w.line.Obey(seen, w.now, w.queued())
}

func (w *lineWalk) move(c *walkedChange) {
	switch c.place {
	case "":
		c.place = "waiting"
	case "waiting":
		sha := strconv.Itoa(1000 + w.commits)
		if e := w.line.Enter(c.patch, sha, w.now, w.queued(), w.rng.IntN(5) == 0); e.Outcome == JoinTurn {
			w.commits++
			w.line, c.sha, c.base, c.approved, c.place = e.Line, sha, w.trunk, false, "checking"
		}
	case "checking":
		if c.needsApproval && !c.approved {
			w.line = w.line.Ask(c.number, c.sha, w.now)
			c.place = "asked"
			return
		}
		w.land(c)
	case "asked":
		if w.rng.IntN(20) == 0 {
			w.line = w.line.Answered(c.number, c.sha, w.now)
			c.approved, c.place = true, "checking"
		}
	}
}

func (w *lineWalk) land(c *walkedChange) {
	w.read(len(w.comments))
	if c.base == w.trunk && w.line.WhyFrozen(c.sha) != "" {
		w.line = w.line.Refuse(c.number, c.sha, w.now)
		return
	}
	if c.base != w.trunk || w.line.WhyNotLand(c.number, c.sha, w.now, w.queued()) != "" {
		w.line = w.line.Overtaken(c.number, c.sha, c.approved, w.now)
		if c.approved {
			c.lost++
		}
		c.place = "waiting"
		return
	}
	switch {
	case w.frozen && !slices.Contains(w.designated, c.sha):
		w.t.Fatalf("%s landed during a freeze that lets only %v pass", c.sha, w.designated)
	case w.frozen:
		w.urgent++
	default:
		for _, o := range w.changes {
			if !c.needsApproval && !o.needsApproval && o.number > 0 && o.number < c.number && o.place != "landed" {
				w.t.Fatalf("%d landed before %d", c.number, o.number)
			}
		}
	}
	w.line = w.line.Leave(c.number, c.sha)
	c.place = "landed"
	w.trunk++
	w.landed++
}
