package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

// longerThanTheWait is how long the programs of these tests run on when nobody ends them.
const longerThanTheWait = "30"

func TestAProgramThatRanOutOfTimeGivesNoAnswer(t *testing.T) {
	t.Parallel()
	start := time.Now()
	res, err := gitRun(time.Second, "", "-c", "alias.wait=!sleep "+longerThanTheWait, "wait")
	if !errors.Is(err, context.DeadlineExceeded) || res.exitCode != -1 {
		t.Errorf("exit code %d, err = %v", res.exitCode, err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("a program with one second to run ended after %s", took)
	}
}

func TestAProgramThatIsDoneIsNotWaitedForAgain(t *testing.T) {
	t.Parallel()
	start := time.Now()
	res, err := gitRun(defaultCmdTimeout, "", "-c", "alias.leave=!sleep "+longerThanTheWait+" & echo done; :", "leave")
	if err != nil || string(res.stdout) != "done\n" {
		t.Errorf("printed %q, err = %v", res.stdout, err)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("waited %s for what the program left behind", took)
	}
}
