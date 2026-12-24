package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

// submission is the commit in the queue that a CI job works on.
type submission struct {
	root, branch, sha string
	cfg               *core.Config
	// number is 0 for a commit that has no place in the line: an automatic revert, or one from an older tbd.
	number int
}

func newSubmission(root string, cfg *core.Config, branch, sha string) submission {
	return submission{root: root, branch: branch, sha: sha, cfg: cfg, number: core.ChangeNumber(strings.TrimPrefix(branch, cfg.QueuePrefix))}
}

// record writes what happened to the change into the line. Without it the change only holds the line until its time runs out.
func (s submission) record(stderr io.Writer, change func(line core.Line, now int64) core.Line) {
	if s.number == 0 {
		return
	}
	err := updateLine(s.root, s.cfg.QueuePrefix, func(line core.Line, _ []string) core.Line { return change(line, time.Now().Unix()) })
	if err != nil {
		fmt.Fprintf(stderr, "! TBD: 変更 %d の結果を列に書けなかった: %v\n", s.number, err)
	}
}

func (s submission) drop() {
	_, _ = gitRun(gitFetchTimeout, s.root, "push", "--quiet", "origin", "--delete", "refs/heads/"+s.branch)
}

// overtaken gives the submission up because it cannot land any more.
func (s submission) overtaken(gh *ghClient, slug string, stderr io.Writer) {
	approved := s.approved(gh, slug)
	s.record(stderr, func(line core.Line, now int64) core.Line { return line.Overtaken(s.number, s.sha, approved, now) })
	s.drop()
	if approved {
		_ = gh.createCommitComment(slug, s.sha, "⚠ 承認されたが、先に別の変更が入ったので、このコミットは trunk に入れられない。`tbd land` をもう一度実行する（出し直したコミットには、新しい承認が要る）")
	}
}

// approved reports whether a person approved a commit of the submission.
func (s submission) approved(gh *ghClient, slug string) bool {
	shas, err := gitRevListReverse(s.root, []string{"origin/" + s.cfg.Trunk + ".." + s.sha})
	if err != nil {
		return false
	}
	for _, sha := range shas {
		_, _, _, body, err := gitCommitMeta(s.root, sha)
		if err != nil {
			continue
		}
		if who, err := gh.isApproved(slug, sha, core.IssuesOf(body), "", s.cfg.Policy.AgentLogins); err == nil && who != "" {
			return true
		}
	}
	return false
}
