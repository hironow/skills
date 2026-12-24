package core

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	LineRef     = "refs/tbd/line"
	LineVersion = 2

	secondsPerMinute = 60
	terminalLease    = 10 * secondsPerMinute
	renewBelow       = 5 * secondsPerMinute
	runLease         = 60 * secondsPerMinute
	forgetAfter      = 30 * 24 * 60 * secondsPerMinute
)

// Line holds every change that has a number, in the order of the numbers. Its JSON is the message of a commit on LineRef.
type Line struct {
	Version int          `json:"version"`
	Next    int          `json:"next"`
	Changes []LineChange `json:"changes"`
	Freeze  *Freeze      `json:"freeze,omitempty"`
	// LastCommand is the newest FreezeCommand that the line knows.
	LastCommand int64 `json:"lastCommand,omitempty"`
}

// LineChange is one change. Times are Unix seconds.
type LineChange struct {
	Number int `json:"number"`
	// Patch identifies the change; it stays the same when a rebase gives the commits new SHAs.
	Patch string `json:"patch"`
	// SHA is the commit submitted last. It is empty while the change waits for its turn.
	SHA   string `json:"sha,omitempty"`
	Until int64  `json:"until"`
	// Asked means that the run of SHA ended to ask for an approval. No terminal waits for the change since then.
	Asked bool `json:"asked,omitempty"`
	// Refused means that the freeze stopped SHA after its checks.
	Refused bool `json:"refused,omitempty"`
	// Base, Wording, Alone and Unwatched are those of the Submission, and Result is how its run ended.
	Base      string `json:"base,omitempty"`
	Wording   string `json:"wording,omitempty"`
	Alone     bool   `json:"alone,omitempty"`
	Unwatched bool   `json:"unwatched,omitempty"`
	Result    Result `json:"result,omitempty"`
}

type JoinOutcome int

const (
	JoinWaiting JoinOutcome = iota
	// JoinFoundRun means that this commit is in the queue already.
	JoinFoundRun
	// JoinTaken means that another commit of the same change is being checked.
	JoinTaken
	// JoinTurn means that nothing is ahead, and the commit may go to the queue.
	JoinTurn
)

// Entry is what a terminal finds when it enters the line, and the line it has to write.
type Entry struct {
	Line    Line
	Number  int
	Outcome JoinOutcome
	// Why says what a waiting change waits for.
	Why string
}

func NewLine() Line { return Line{Version: LineVersion, Next: 1} }

func (l Line) CheckVersion() error {
	if l.Version != LineVersion {
		return fmt.Errorf("%s の形式が version %d で、この tbd は version %d しか読めない。tbd を更新する", LineRef, l.Version, LineVersion)
	}
	return nil
}

// LineRefs is what git ls-remote says about LineRef and the branches.
type LineRefs struct {
	// Commit is on LineRef, and Heads has the commit of every branch.
	Commit string
	Heads  map[string]string
	// Queued has the names of the queue branches without the prefix.
	Queued []string
}

func ParseLineRefs(lsRemote, queuePrefix string) LineRefs {
	refs := LineRefs{Heads: map[string]string{}}
	for _, row := range ParseNonEmptyLines(lsRemote) {
		sha, ref, _ := strings.Cut(row, "\t")
		branch, isBranch := strings.CutPrefix(ref, "refs/heads/")
		switch {
		case ref == LineRef:
			refs.Commit = sha
		case isBranch:
			refs.Heads[branch] = sha
			if name, ok := strings.CutPrefix(branch, queuePrefix); ok {
				refs.Queued = append(refs.Queued, name)
			}
		}
	}
	return refs
}

// SubmissionName is the name of a numbered queue branch without the queue prefix.
func SubmissionName(number int, sha string) string {
	return strconv.Itoa(number) + "-" + sha[:min(12, len(sha))]
}

// ChangeNumber returns the number in a queue branch's name without the prefix, or 0 when it has none.
func ChangeNumber(name string) int {
	number, sha, _ := strings.Cut(name, "-")
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 || len(sha) != 12 || strings.Trim(sha, "0123456789abcdef") != "" {
		return 0
	}
	return n
}

// Join puts the change back in the line, or at its end when it has no number yet. queued has the names of the
// submissions whose queue branch exists.
func (l Line) Join(patch, head string, now int64, queued []string) (Line, int, JoinOutcome) {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Patch == patch })
	if i < 0 {
		number := l.Next
		l.Changes = slices.DeleteFunc(slices.Clone(l.Changes), func(c LineChange) bool { return c.forgotten(now, queued) })
		l.Changes = append(l.Changes, LineChange{Number: number, Patch: patch, Until: now + terminalLease})
		l.Next++
		return l, number, JoinWaiting
	}
	c := l.Changes[i]
	if c.queued(queued) {
		switch {
		case c.SHA == head:
			return l, c.Number, JoinFoundRun
		case now < c.Until:
			return l, c.Number, JoinTaken
		}
	}
	return l.write(c.Number, c.SHA, func(c *LineChange) {
		if c.SHA != "" || c.Until-now < renewBelow {
			c.Until = now + terminalLease
		}
		c.withdraw()
	}), c.Number, JoinWaiting
}

// Enter joins the line, and submits head at once when it is the change's turn. During a freeze that is so for an urgent
// change, whose checks may start before anybody designated it, and for a designated commit.
func (l Line) Enter(patch, head string, now int64, queued []string, urgent bool) Entry {
	line, number, outcome := l.Join(patch, head, now, queued)
	e := Entry{Line: line, Number: number, Outcome: outcome}
	if outcome != JoinWaiting {
		return e
	}
	switch frozen := line.WhyFrozen(head); {
	case frozen != "" && !urgent:
		e.Why = frozen + "。障害の直しなら tbd land --urgent で先に検査する"
	case line.Freeze == nil:
		e.Why = line.whyBehind(number, now, queued)
	}
	if e.Why == "" {
		e.Line, e.Outcome = line.Submit(number, head, now), JoinTurn
	}
	return e
}

// Ahead returns the numbers of the earlier changes that hold the line.
func (l Line) Ahead(number int, now int64, queued []string) []int {
	var ahead []int
	for _, c := range l.Changes {
		if c.Number < number && c.holdsLine(now, queued) {
			ahead = append(ahead, c.Number)
		}
	}
	return ahead
}

// Submitted reports whether sha is the submission of the change that counts.
func (l Line) Submitted(number int, sha string) bool {
	return slices.ContainsFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == sha })
}

// TakenOver reports whether another terminal submitted the change: its commit counts, and it is none of own. The queue
// branch can be missing because that terminal is still pushing it, or because somebody withdrew it.
func (l Line) TakenOver(number int, now int64, own ...string) bool {
	return slices.ContainsFunc(l.Changes, func(c LineChange) bool {
		return c.Number == number && c.SHA != "" && !slices.Contains(own, c.SHA) && now < c.Until
	})
}

// WhyNotLand says why a checked commit may not land now. It is empty when it may. number is 0 for a commit without one.
func (l Line) WhyNotLand(number int, sha string, now int64, queued []string) string {
	if why := l.WhyFrozen(sha); why != "" {
		return why
	}
	if number == 0 {
		return ""
	}
	if !l.Submitted(number, sha) {
		return fmt.Sprintf("変更 %d には、別のコミットが出し直されている", number)
	}
	if l.Freeze != nil {
		return ""
	}
	return l.whyBehind(number, now, queued)
}

func (l Line) whyBehind(number int, now int64, queued []string) string {
	ahead := l.Ahead(number, now, queued)
	if ahead == nil {
		return ""
	}
	return "先に入った変更 " + joinNumbers(ahead) + " が列にいる"
}

func joinNumbers(numbers []int) string {
	names := make([]string, len(numbers))
	for i, n := range numbers {
		names[i] = strconv.Itoa(n)
	}
	return strings.Join(names, ", ")
}

// Submit records the commit that goes to the queue. The caller checks Ahead on the same state.
func (l Line) Submit(number int, sha string, now int64) Line {
	return l.write(number, "", func(c *LineChange) { c.SHA, c.Until = sha, now+runLease })
}

// Renew keeps a change in the line while its run goes on and its queue branch is there. It revives nothing that already
// let go of the line.
func (l Line) Renew(number int, sha string, now int64, queued []string) Line {
	return l.write(number, sha, func(c *LineChange) {
		if c.queued(queued) && now < c.Until && c.Until-now < renewBelow {
			c.Until = now + terminalLease
		}
	})
}

// Release lets go of the line and keeps the number.
func (l Line) Release(number int, sha string, now int64) Line {
	return l.write(number, sha, func(c *LineChange) { c.Until = now })
}

// Ask lets go of the line until somebody approves sha.
func (l Line) Ask(number int, sha string, now int64) Line {
	return l.write(number, sha, func(c *LineChange) { c.Until, c.Asked = now, true })
}

// AskedFor reports whether the run of sha ended to ask for an approval.
func (l Line) AskedFor(number int, sha string) bool {
	return slices.ContainsFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == sha && c.Asked })
}

// Answered puts an approved change back in the line while its run starts again.
func (l Line) Answered(number int, sha string, now int64) Line {
	return l.write(number, sha, func(c *LineChange) { c.Until = now + runLease })
}

// Abandon releases a commit that this terminal could not push, unless another terminal did.
func (l Line) Abandon(number int, sha string, now int64, queued []string) Line {
	if slices.Contains(queued, SubmissionName(number, sha)) {
		return l
	}
	return l.Release(number, sha, now)
}

// Overtaken records that sha cannot land any more. The line waits a little for the terminal that submits the change again.
func (l Line) Overtaken(number int, sha string, now int64) Line {
	return l.write(number, sha, func(c *LineChange) {
		c.Until = now + terminalLease
		if c.Asked {
			c.Until = now
		}
		c.withdraw()
	})
}

// Leave removes a change that landed or was rejected.
func (l Line) Leave(number int, sha string) Line {
	l.Changes = slices.DeleteFunc(slices.Clone(l.Changes), func(c LineChange) bool { return c.Number == number && c.SHA == sha })
	return l
}

// write changes a copy of the entry, and only while sha is still its submission: a late run must not touch a newer one.
func (l Line) write(number int, sha string, change func(*LineChange)) Line {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == sha })
	if i < 0 {
		return l
	}
	l.Changes = slices.Clone(l.Changes)
	change(&l.Changes[i])
	return l
}

// withdraw forgets the submission and what happened to it.
func (c *LineChange) withdraw() {
	c.SHA, c.Asked, c.Refused = "", false, false
}

func (c LineChange) queued(queued []string) bool {
	return c.SHA != "" && slices.Contains(queued, SubmissionName(c.Number, c.SHA))
}

func (c LineChange) holdsLine(now int64, queued []string) bool {
	return now < c.Until && (!c.Asked || c.queued(queued))
}

func (c LineChange) forgotten(now int64, queued []string) bool {
	return !c.holdsLine(now, queued) && !c.queued(queued) && now >= c.Until+forgetAfter
}
