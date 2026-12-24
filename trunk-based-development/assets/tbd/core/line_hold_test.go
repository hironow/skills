package core

import (
	"slices"
	"testing"
)

func TestAChangeThatWaitsForItsFirstApprovalDoesNotHoldTheLine(t *testing.T) {
	const sha = "0123456789abcdef"
	asked := joined("a", "b").Submit(1, sha, start).Ask(1, sha, start)
	queued := queuedSubmissions(asked)
	if got := asked.Ahead(2, start, queued); got != nil {
		t.Errorf("not answered yet: ahead %v", got)
	}
	if got := asked.Renew(1, sha, start, []string{SubmissionName(1, sha)}); !slices.Equal(got.Changes, asked.Changes) {
		t.Errorf("its terminal brought it back: %+v", got.Changes)
	}
	answered := asked.Answered(1, sha, start)
	if answered.Ahead(2, start+59*minute, queued) == nil || answered.Ahead(2, start+60*minute, queued) != nil {
		t.Errorf("want an approved change to hold the line for the time of a run: %+v", answered.Changes[0])
	}
	if _, _, got := asked.Join("a", sha, start, queued); got != JoinFoundRun {
		t.Errorf("the same commit again: got outcome %v", got)
	}
	if got, _, outcome := asked.Join("a", "rebased", start, queued); outcome != JoinWaiting || got.Changes[0].AskedAt != 0 {
		t.Errorf("rebased: got outcome %v, %+v", outcome, got.Changes[0])
	}
	if _, _, outcome := answered.Join("a", "rebased", start, queued); outcome != JoinTaken {
		t.Errorf("another commit while the approved one is about to land: got outcome %v", outcome)
	}
	if got := asked.Overtaken(1, sha, false, start).Changes[0]; got.LostApprovals != 1 {
		t.Errorf("it asked, and the run went on: an approval is lost even when GitHub cannot be asked: %+v", got)
	}
	if old := asked.Ask(1, "old", start+1).Answered(1, "old", start+1); !slices.Equal(old.Changes, asked.Changes) {
		t.Errorf("an old run changed it: %+v", old.Changes)
	}
}

func TestARepeatedRequestHoldsTheLine(t *testing.T) {
	line, now := joined("a", "b"), start
	heldAfter := func(l Line, after int64) bool { return l.Ahead(2, now+after, queuedSubmissions(l)) != nil }
	ask := func(sha string) { line = line.Submit(1, sha, now).Ask(1, sha, now) }
	overtakeAfter := func(sha string, wait int64) {
		now += wait
		line = line.Answered(1, sha, now).Overtaken(1, sha, true, now)
	}
	ask("s1")
	overtakeAfter("s1", minute)
	for i, sha := range []string{"s2", "s3"} {
		ask(sha)
		if !heldAfter(line, 14*minute) || heldAfter(line, 15*minute) {
			t.Fatalf("repeated request %d: want a hold of 15 minutes", i+1)
		}
		overtakeAfter(sha, 20*minute)
	}
	ask("s4")
	if !heldAfter(line, 100*24*60*minute) {
		t.Fatal("after 2 holds that expired, the next one must last until the answer")
	}
	if got := line.Ahead(2, now, nil); got != nil {
		t.Errorf("withdrawn (no queue ref): still ahead %v", got)
	}
	if heldAfter(line.Answered(1, "s4", now), 60*minute) {
		t.Error("answered, and the run died: the line is still held")
	}
}

func TestAPartialApprovalKeepsTheDeadlineOfTheHold(t *testing.T) {
	line := joined("a", "b").Submit(1, "s1", start).Overtaken(1, "s1", true, start).Submit(1, "s2", start).Ask(1, "s2", start)
	again := line.Answered(1, "s2", start+10*minute).Ask(1, "s2", start+11*minute)
	queued := queuedSubmissions(again)
	if again.Ahead(2, start+14*minute, queued) == nil || again.Ahead(2, start+15*minute, queued) != nil {
		t.Fatalf("got %+v", again.Changes[0])
	}
}

func TestAPartialApprovalDoesNotMakeAHoldEndless(t *testing.T) {
	line := joined("a", "b").Submit(1, "s1", start).Overtaken(1, "s1", true, start)
	line = line.Submit(1, "s2", start).Ask(1, "s2", start).Overtaken(1, "s2", true, start+20*minute)
	again := line.Submit(1, "s3", start).Ask(1, "s3", start).Answered(1, "s3", start+16*minute).Ask(1, "s3", start+17*minute)
	if got := again.Changes[0]; got.ExpiredHolds != 2 || again.Ahead(2, start+17*minute, queuedSubmissions(again)) != nil {
		t.Errorf("the second hold expired before the answer: got %+v", got)
	}
	endless := again.Overtaken(1, "s3", true, start).Submit(1, "s4", start).Ask(1, "s4", start).Answered(1, "s4", start).Ask(1, "s4", start)
	if endless.Ahead(2, start+100*24*60*minute, queuedSubmissions(endless)) == nil {
		t.Errorf("the third hold still waits for the rest of the answer: got %+v", endless.Changes[0])
	}
}

func TestAnAnswerInTimeIsNotAnExpiredHold(t *testing.T) {
	line := joined("a").Submit(1, "s1", start).Overtaken(1, "s1", true, start)
	for _, sha := range []string{"s2", "s3", "s4"} {
		line = line.Submit(1, sha, start).Ask(1, sha, start).Answered(1, sha, start+minute).Overtaken(1, sha, true, start+20*minute)
	}
	if c := line.Changes[0]; c.ExpiredHolds != 0 || c.LostApprovals != 4 {
		t.Fatalf("got %+v", c)
	}
}
