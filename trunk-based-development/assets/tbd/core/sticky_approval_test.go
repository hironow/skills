package core

import "testing"

func TestAnApprovalSticksOnlyToWhatThePersonSaw(t *testing.T) {
	for name, tc := range map[string]struct {
		wanted         string
		since, missing []string
		want           bool
	}{
		"the same content":                          {wanted: "a", want: true},
		"another content":                           {wanted: "b"},
		"others came below":                         {wanted: "a", since: []string{"x", "y"}, want: true},
		"it landed since":                           {wanted: "a", since: []string{"x", "a"}},
		"what was below came again":                 {wanted: "a", since: []string{"x", "y"}, missing: []string{"y"}, want: true},
		"the only one below came again":             {wanted: "a", since: []string{"y"}, missing: []string{"y"}, want: true},
		"a commit below is missing":                 {wanted: "a", since: []string{"x"}, missing: []string{"y"}},
		"one of two equal commits below is missing": {wanted: "a", since: []string{"x", "y"}, missing: []string{"x", "x"}},
	} {
		if why := WhyApprovalDoesNotStick([]string{"a"}, []string{tc.wanted}, tc.since, tc.missing); (why == "") != tc.want {
			t.Errorf("%s: %q", name, why)
		}
	}
}
