package core

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	// OldLineRef is where tbd 0.1.0-rc.4 keeps the line. A git proxy that lets only branches through refuses it.
	OldLineRef  = "refs/tbd/line"
	LineVersion = 2
	// retiredVersion stops every tbd that still writes to OldLineRef.
	retiredVersion = LineVersion + 1

	lineName = "line"

	forgetAfter = 30 * 24 * 60 * 60
	// leaseTime is longer than a push takes, and short enough to wait for a terminal that died.
	leaseTime = 20
)

// Line holds every change that has a number, the submitted ones in the order in which they were submitted. Its Message is that of a commit on LineBranch.
type Line struct {
	Version int          `json:"version"`
	Next    int          `json:"next"`
	Changes []LineChange `json:"changes"`
	Freeze  *Freeze      `json:"freeze,omitempty"`
	// LastCommand is the newest FreezeCommand that the line knows.
	LastCommand int64  `json:"lastCommand,omitempty"`
	Lease       *Lease `json:"lease,omitempty"`
	// Title says what the steps since the line was read did.
	Title string `json:"-"`
}

// Lease lets one change be submitted while the others wait. It only saves runs: the push that writes the line decides who won.
type Lease struct {
	Number int   `json:"number"`
	Since  int64 `json:"since"`
}

// LineChange is one change. Its time is in Unix seconds.
type LineChange struct {
	Number int `json:"number"`
	// Patch identifies the change; it stays the same when a rebase gives the commits new SHAs.
	Patch string `json:"patch"`
	// SHA is the commit in the queue. It is empty while nothing of the change is there.
	SHA string `json:"sha,omitempty"`
	// Since is when the change came into the line, or lost its last submission.
	Since int64 `json:"since"`
	// Base, Wording, Alone, Unwatched and Urgent are those of the Submission, and Result is how its run ended.
	Base      string `json:"base,omitempty"`
	Wording   string `json:"wording,omitempty"`
	Alone     bool   `json:"alone,omitempty"`
	Unwatched bool   `json:"unwatched,omitempty"`
	Urgent    bool   `json:"urgent,omitempty"`
	// Withdrawn means that a person gave the change up. It never lands, and the next job takes it out of the queue.
	Withdrawn bool   `json:"withdrawn,omitempty"`
	Result    Result `json:"result,omitempty"`
	// FailedChecks are the names of the jobs that failed when Result is ResultFailed.
	FailedChecks []string `json:"failedChecks,omitempty"`
	// AwaitingApproval are the commits without a valid approval when Result is ResultAsked, sorted by their SHAs. It is empty when an older
	// tbd wrote the line after that.
	AwaitingApproval []string `json:"awaitingApproval,omitempty"`
	// PassedIn is the run that told first that the commit passed. It is 0 when an older tbd wrote the line after that.
	PassedIn int64 `json:"passedIn,omitempty"`
	// StoppedIn is the attempt that stopped without a result and was told to the author. Only ResultNone can have it.
	StoppedIn *RunAttempt `json:"stoppedIn,omitempty"`
	// Reason says why the change was restacked, or returned when it has no SHA. Detail is for people.
	Reason Reason `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Restacked means that a job pushed the commit. That push starts no run, so a job has to start one.
	Restacked bool `json:"restacked,omitempty"`
}

// RunAttempt is one attempt of a run: GitHub keeps the number of a run that starts again.
type RunAttempt struct {
	Run     int64 `json:"run"`
	Attempt int   `json:"attempt"`
}

type JoinOutcome int

const (
	JoinWaiting JoinOutcome = iota
	// JoinFoundRun means that this commit is in the queue already.
	JoinFoundRun
	// JoinTaken means that another commit of the same change is being checked.
	JoinTaken
)

// LineBranch is the branch that keeps the line. The rules that let queue branches in let it in too.
func LineBranch(queuePrefix string) string { return queuePrefix + lineName }

func NewLine() Line { return Line{Version: LineVersion, Next: 1} }

func (l Line) Lend(number int, now int64) Line {
	l.Lease = &Lease{Number: number, Since: now}
	return l.sayOf(number, "これから queue に出す")
}

// TakeBack ends the lease of a change that the remote did not let into the queue, and forgets the change. One that a job returned before
// stays returned.
func (l Line) TakeBack(number int) Line {
	if l.Lease != nil && l.Lease.Number == number {
		l.Lease = nil
	}
	l.Changes = slices.DeleteFunc(slices.Clone(l.Changes), func(c LineChange) bool { return c.Number == number && c.isUnsent() })
	return l.sayOf(number, "queue に出せなかった")
}

// IsLeased reports whether a change other than number has the lease.
func (l Line) IsLeased(number int, now int64) bool {
	return l.Lease != nil && l.Lease.Number != number && l.Lease.holds(now)
}

// holds reports whether the lease is not over. A time in the future comes from a wrong clock.
func (l Lease) holds(now int64) bool { return l.Since <= now && now < l.Since+leaseTime }

// isUnsent reports whether c got a number, and then no commit of it got into the queue.
func (c LineChange) isUnsent() bool { return c.SHA == "" && c.Reason == "" }

// isAbandoned reports whether nobody brings c into the queue any more: its terminal died in the middle of that, or a job returned it long
// ago. A terminal that waits for its turn needs no number before that.
func (l Line) isAbandoned(c LineChange, now int64) bool {
	if c.isUnsent() {
		return l.Lease == nil || l.Lease.Number != c.Number || !l.Lease.holds(now)
	}
	return c.SHA == "" && now >= c.Since+forgetAfter
}

func (l Line) CheckVersion() error {
	if l.Version != LineVersion {
		return fmt.Errorf("列の形式が version %d で、この tbd は version %d しか読めない。tbd を更新する", l.Version, LineVersion)
	}
	return nil
}

// Printable takes out what controls the terminal that shows the line: everybody who can push to the queue can write it.
func (l Line) Printable() Line {
	l.Changes = slices.Clone(l.Changes)
	for i := range l.Changes {
		c := &l.Changes[i]
		c.SHA, c.Reason, c.Detail = StripTerminalControls(c.SHA), Reason(StripTerminalControls(string(c.Reason))), StripTerminalControls(c.Detail)
		c.FailedChecks, c.AwaitingApproval = printable(c.FailedChecks), printable(c.AwaitingApproval)
	}
	return l
}

func printable(texts []string) []string {
	texts = slices.Clone(texts)
	for i, text := range texts {
		texts[i] = StripTerminalControls(text)
	}
	return texts
}

// Follow adds what old, the line on OldLineRef, knows better: an older tbd goes on writing it until the trunk has this one. It leaves
// the changes behind: the tbd that submitted them still lands them from the old line, and a change that both lines had would look
// withdrawn to one when the other lands it.
func (l Line) Follow(old Line) (Line, error) {
	if old.Version != retiredVersion {
		if err := old.CheckVersion(); err != nil {
			return Line{}, err
		}
	}
	l.Next = max(l.Next, old.Next)
	if old.LastCommand > l.LastCommand {
		l.Freeze, l.LastCommand = old.Freeze, old.LastCommand
	}
	return l, nil
}

// Retire returns the line to leave on OldLineRef, and false when an older tbd cannot write there any more.
func (l Line) Retire() (Line, bool) {
	if l.Version != LineVersion {
		return l, false
	}
	l.Version = retiredVersion
	return l, true
}

// LineRefs is what git ls-remote says about OldLineRef and the branches.
type LineRefs struct {
	// Commit is on LineBranch, Old is on OldLineRef, and Heads has the commit of every other branch.
	Commit, Old string
	Heads       map[string]string
	// Queued has the names of the queue branches without the prefix.
	Queued []string
}

func ParseLineRefs(lsRemote, queuePrefix string) LineRefs {
	refs := LineRefs{Heads: map[string]string{}}
	for _, row := range ParseNonEmptyLines(lsRemote) {
		sha, ref, _ := strings.Cut(row, "\t")
		branch, isBranch := strings.CutPrefix(ref, "refs/heads/")
		switch {
		case ref == OldLineRef:
			refs.Old = sha
		case isBranch && branch == LineBranch(queuePrefix):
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

// CheckLine returns an error when a change with a number is in the queue and no line gave it that number. old is the line on
// OldLineRef, or the zero Line.
func (r LineRefs) CheckLine(old Line, queuePrefix string) error {
	i := slices.IndexFunc(r.Queued, func(name string) bool { return ChangeNumber(name) >= max(1, old.Next) })
	if r.Commit != "" || i < 0 {
		return nil
	}
	line := LineBranch(queuePrefix)
	return fmt.Errorf("%s が無いのに、番号の付いた %s が queue にある。queue には触らない。%s を消したなら、GitHub の画面から戻す。戻せなければ、番号の付いた branch を全部消して、もう一度 tbd land を実行する", line, queuePrefix+r.Queued[i], line)
}

// CheckTrunk returns an error when the trunk is not on the remote. Every submission would look as if its trunk had moved then.
func (r LineRefs) CheckTrunk(trunk string) error {
	if r.Heads[trunk] == "" {
		return fmt.Errorf("リモートに trunk の %s が無い。queue には触らない。.tbd/config.yaml の trunk と、リモートの branch を確かめる", trunk)
	}
	return nil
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

func joinNumbers(numbers []int) string {
	names := make([]string, len(numbers))
	for i, n := range numbers {
		names[i] = strconv.Itoa(n)
	}
	return strings.Join(names, ", ")
}

// write changes a copy of the entry, and only while sha is still its submission: a late run must not touch a newer one.
func (l Line) write(number int, sha, what string, change func(*LineChange)) Line {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == sha })
	if i < 0 {
		return l
	}
	l.Changes = slices.Clone(l.Changes)
	change(&l.Changes[i])
	return l.sayOf(number, what)
}

func (c LineChange) queued(queued []string) bool {
	return c.SHA != "" && slices.Contains(queued, SubmissionName(c.Number, c.SHA))
}
