package core

import (
	"math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- a walk needs a seed so that it can be repeated
	"strconv"
	"testing"
)

// TestRandomWalksKeepTheOrderOfTheModel plays the module holding of glossary/Spec/tbd_order.qnt with the functions tbd runs.
func TestRandomWalksKeepTheOrderOfTheModel(t *testing.T) {
	landed := 0
	for seed := range uint64(500) {
		landed += walkLine(t, rand.New(rand.NewPCG(seed, 1)))
	}
	if landed < 4500 {
		t.Fatalf("only %d of 6000 changes landed: the walks prove too little", landed)
	}
}

type walkedChange struct {
	patch, sha, place  string
	number, base, lost int
	needsApproval      bool
}

func walkLine(t *testing.T, rng *rand.Rand) (landings int) {
	t.Helper()
	line, now, trunk, commits := NewLine(), start, 0, 0
	changes := make([]walkedChange, 12)
	for i := range changes {
		changes[i] = walkedChange{patch: "p" + strconv.Itoa(i), needsApproval: rng.IntN(4) == 0}
	}
	for range 1500 {
		now += int64(rng.IntN(60))
		for i := range changes {
			if c := &changes[i]; c.place == "waiting" {
				line, c.number, _ = line.Join(c.patch, "", now, queuedSubmissions(line))
			} else {
				line = line.Renew(c.number, c.sha, now)
			}
		}
		c := &changes[rng.IntN(len(changes))]
		turn := line.Ahead(c.number, now, queuedSubmissions(line)) == nil
		switch c.place {
		case "":
			c.place = "waiting"
		case "waiting":
			if turn {
				commits++
				c.sha, c.base, c.place = "s"+strconv.Itoa(commits), trunk, "checking"
				line = line.Submit(c.number, c.sha, now)
			}
		case "checking", "approved":
			if c.place == "checking" && c.needsApproval {
				line = line.Ask(c.number, c.sha, now)
				c.place = "asked"
				break
			}
			if c.base != trunk || !turn {
				approved := c.place == "approved"
				line = line.Overtaken(c.number, c.sha, approved, now)
				c.place = "waiting"
				if approved {
					c.lost++
				}
				break
			}
			line = line.Leave(c.number, c.sha)
			c.place = "landed"
			trunk++
			landings++
			for _, o := range changes {
				if !c.needsApproval && !o.needsApproval && o.number > 0 && o.number < c.number && o.place != "landed" {
					t.Fatalf("%d landed before %d", c.number, o.number)
				}
			}
		case "asked":
			if rng.IntN(20) == 0 {
				line = line.Answered(c.number, c.sha, now)
				c.place = "approved"
			}
		}
	}
	for _, c := range changes {
		earlier := 0
		for _, o := range changes {
			if o.needsApproval && o.number < c.number {
				earlier++
			}
		}
		if c.lost > 3+earlier {
			t.Fatalf("change %d lost %d approvals; %d earlier ones need one", c.number, c.lost, earlier)
		}
	}
	return landings
}
