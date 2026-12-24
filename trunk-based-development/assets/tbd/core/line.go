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

	forgetAfter = 30 * 24 * 60 * 60
	// leaseTime is longer than a push takes, and short enough to wait for a terminal that died.
	leaseTime = 20
)

// Line holds every change that has a number, the submitted ones in the order in which they were submitted. Its JSON is the message of a commit on LineRef.
type Line struct {
	Version int          `json:"version"`
	Next    int          `json:"next"`
	Changes []LineChange `json:"changes"`
	Freeze  *Freeze      `json:"freeze,omitempty"`
	// LastCommand is the newest FreezeCommand that the line knows.
	LastCommand int64  `json:"lastCommand,omitempty"`
	Lease       *Lease `json:"lease,omitempty"`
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
)

func NewLine() Line { return Line{Version: LineVersion, Next: 1} }

func (l Line) Lend(number int, now int64) Line {
	l.Lease = &Lease{Number: number, Since: now}
	return l
}

// IsLeased reports whether a change other than number has the lease. A time in the future comes from a wrong clock.
func (l Line) IsLeased(number int, now int64) bool {
	return l.Lease != nil && l.Lease.Number != number && l.Lease.Since <= now && now < l.Lease.Since+leaseTime
}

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
func (l Line) write(number int, sha string, change func(*LineChange)) Line {
	i := slices.IndexFunc(l.Changes, func(c LineChange) bool { return c.Number == number && c.SHA == sha })
	if i < 0 {
		return l
	}
	l.Changes = slices.Clone(l.Changes)
	change(&l.Changes[i])
	return l
}

func (c LineChange) queued(queued []string) bool {
	return c.SHA != "" && slices.Contains(queued, SubmissionName(c.Number, c.SHA))
}
