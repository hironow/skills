package invoice

import (
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	future := time.Now().Add(time.Hour)
	for _, c := range []struct {
		inv  Invoice
		want Status
	}{
		{Invoice{Due: future}, Open},
		{Invoice{Due: past}, Overdue},
		{Invoice{Due: past, Paid: true}, Settled},
	} {
		if got := Classify(c.inv); got != c.want {
			t.Errorf("Classify(%+v) = %v, want %v", c.inv, got, c.want)
		}
	}
}

type sent []string

func (s *sent) Notify(id string) error { *s = append(*s, id); return nil }

func TestRemindOnlyOverdue(t *testing.T) {
	var s sent
	_ = Remind(Invoice{ID: "a", Due: time.Now().Add(-time.Hour)}, &s)
	_ = Remind(Invoice{ID: "b", Due: time.Now().Add(time.Hour)}, &s)
	if len(s) != 1 || s[0] != "a" {
		t.Errorf("sent %v, want [a]", s)
	}
}
