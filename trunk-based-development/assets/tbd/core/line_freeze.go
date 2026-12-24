package core

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	VerbFreeze    = "freeze"
	VerbDesignate = "designate"
	VerbUnfreeze  = "unfreeze"

	patFreezeCommand = `^ */tbd +(?:(freeze|unfreeze)|(designate) +([0-9a-f]{7,40}))\s*$`
)

// Freeze is on while an incident lasts. Only the designated commits may land.
type Freeze struct {
	Issue      int      `json:"issue"`
	Designated []string `json:"designated,omitempty"`
}

// FreezeCommand is a comment of a person who may write it. ID and Issue are the comment's.
type FreezeCommand struct {
	ID    int64
	Issue int
	Verb  string
	SHA   string
}

// ParseFreezeCommand reads a comment that holds one command and nothing else. The words stand on one line with spaces
// between them: the guard against agents sees a line break in JSON as text.
func ParseFreezeCommand(body string) (verb, sha string) {
	m := regexp.MustCompile(patFreezeCommand).FindStringSubmatch(body)
	if m == nil {
		return "", ""
	}
	return m[1] + m[2], m[3]
}

// FreezeCommandOf leaves only the author's permission to check. An edited comment does not count, because everybody who
// can push can edit it.
func FreezeCommandOf(c IssueComment, agentLogins []string) (FreezeCommand, bool) {
	verb, sha := ParseFreezeCommand(c.Body)
	if verb == "" || c.UpdatedAt != c.CreatedAt || !c.byPerson(agentLogins) {
		return FreezeCommand{}, false
	}
	return FreezeCommand{ID: c.ID, Issue: c.Issue, Verb: verb, SHA: sha}, true
}

// IssueOfURL returns the number at the end of an issue's URL, or 0.
func IssueOfURL(url string) int {
	number, err := strconv.Atoi(url[strings.LastIndex(url, "/")+1:])
	if err != nil {
		return 0
	}
	return number
}

// Obey applies the commands that the line does not know yet, in the order in which they were written.
func (l Line) Obey(commands []FreezeCommand, now int64, queued []string) Line {
	byID := func(a, b FreezeCommand) int { return cmp.Compare(a.ID, b.ID) }
	for _, c := range slices.SortedFunc(slices.Values(commands), byID) {
		if c.ID <= l.LastCommand {
			continue
		}
		l.LastCommand = c.ID
		switch {
		case c.Verb == VerbFreeze && l.Freeze == nil:
			l.Freeze = &Freeze{Issue: c.Issue}
		case c.Verb == VerbDesignate && l.Freeze != nil:
			l.Freeze = &Freeze{Issue: l.Freeze.Issue, Designated: append(slices.Clone(l.Freeze.Designated), c.SHA)}
		case c.Verb == VerbUnfreeze:
			l.Freeze = nil
			l = l.resume(now, queued)
		}
	}
	return l
}

// resume gives the refused changes that are still in the queue the time to run again.
func (l Line) resume(now int64, queued []string) Line {
	l.Changes = slices.Clone(l.Changes)
	for i, c := range l.Changes {
		if c.Refused && c.queued(queued) {
			l.Changes[i].Until = now + runLease
		}
		l.Changes[i].Refused = false
	}
	return l
}

// WhyFrozen says why the freeze keeps sha off the trunk. It is empty when sha may pass.
func (l Line) WhyFrozen(sha string) string {
	if l.Freeze == nil || slices.ContainsFunc(l.Freeze.Designated, func(d string) bool { return strings.HasPrefix(sha, d) }) {
		return ""
	}
	return fmt.Sprintf("trunk は凍結中（issue #%d）", l.Freeze.Issue)
}

// FreezeStatus answers a command.
func (l Line) FreezeStatus() string {
	if l.Freeze == nil {
		return "▶ 凍結していない。待っている変更は、番号の順に進む。"
	}
	lands := "まだ何も指定していないので、何も入らない"
	if l.Freeze.Designated != nil {
		lands = "入るのは、指定した " + strings.Join(l.Freeze.Designated, ", ") + " だけ"
	}
	return fmt.Sprintf("⏸ trunk は凍結中（issue #%d）。%s。admin / maintain の人が、`/tbd designate <sha>` で指定し、`/tbd unfreeze` で解く。", l.Freeze.Issue, lands)
}

// RefusalNotice tells the people of the incident which commit waits for them.
func RefusalNotice(sha, subject, queueRef string) string {
	return fmt.Sprintf("⏸ %s（%s）は検査に通ったが、凍結中なので反映していない。queue の `%s` に残してある。\n障害の直しとして入れるなら、admin / maintain の人が次の 1 行だけをコメントする。指定しなければ、凍結が終わった後に続きから進む。\n/tbd designate %s", sha, subject, queueRef, sha[:min(12, len(sha))])
}

// Refuse records that the freeze stopped a submission that passed its checks. It stays in the queue.
func (l Line) Refuse(number int, sha string, now int64) Line {
	return l.write(number, sha, now, func(c *LineChange) { c.Refused = true })
}
