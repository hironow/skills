package core

import (
	"slices"
	"testing"
)

func TestFindTestsLetAFileThrough(t *testing.T) {
	file := foundFile{path: "./a/b.md", depth: 2}
	cases := []struct {
		tests string
		want  answer
	}{
		{`-name '*.md'`, certain},
		{`-name '*.go'`, never},
		{`-iname B.MD`, certain},
		{`-path './a/*'`, certain},
		{`-regex '.*/b\.\(md\|go\)'`, certain},
		{`-type f`, certain},
		{`-type d`, never},
		{`! -name '*.md'`, never},
		{`-not -name '*.go' -type f`, certain},
		{`-name x -o -name b.md`, certain},
		{`-name b.md -name x -o -type f`, certain},
		{`-name b.md \( -name x -o -type d \)`, never},
		{`-mtime -1`, perhaps},
		{`-mtime -1 -name x`, never},
		{`! -user me`, perhaps},
		{`-name x , -type f`, certain},
		{`-name "$x"`, perhaps},
	}
	for _, tc := range cases {
		e := findTests{words: ParseBashScript("find " + tc.tests).Events[0].Words[1:], file: file, patterns: map[string]filePattern{}}
		if got := e.list(certain); got != tc.want {
			t.Errorf("find %s = %d, want %d", tc.tests, got, tc.want)
		}
	}
}

func TestFindTestsReachAnAction(t *testing.T) {
	file := foundFile{path: "./a/b.md", depth: 2}
	cases := []struct {
		tests   string
		actions []int
		prunes  bool
		outside bool
	}{
		{`-delete`, []int{0}, false, false},
		{`-name x -delete`, nil, false, false},
		{`-name x -prune -o -print`, []int{4}, false, false},
		{`-name b.md -prune -o -print`, nil, true, false},
		{`-mtime -1 -prune -o -print`, []int{4}, false, false},
		{`-exec grep x {} \; -print`, []int{0, 5}, false, false},
		{`-exec grep x {} + -print`, []int{0, 5}, false, false},
		{`-maxdepth 1 -delete`, []int{2}, false, true},
		{`-maxdepth 2 -delete`, []int{2}, false, false},
	}
	for _, tc := range cases {
		e := findTests{words: ParseBashScript("find " + tc.tests).Events[0].Words[1:], file: file, patterns: map[string]filePattern{}}
		if e.list(certain); !slices.Equal(e.actions, tc.actions) || e.isPruned != tc.prunes || e.isOutside != tc.outside {
			t.Errorf("find %s: actions %v, prunes %t, outside %t", tc.tests, e.actions, e.isPruned, e.isOutside)
		}
	}
}
