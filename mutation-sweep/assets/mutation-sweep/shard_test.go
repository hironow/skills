package main

import (
	"fmt"
	"slices"
	"testing"
)

func TestParseShardReadsAPartOfTheWhole(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Shard
	}{
		{"1/2", Shard{Index: 1, Count: 2}},
		{"2/2", Shard{Index: 2, Count: 2}},
		{"1/1", Shard{Index: 1, Count: 1}},
		{"3/4", Shard{Index: 3, Count: 4}},
	} {
		got, err := ParseShard(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseShard(%q) = %+v, %v; want %+v", tc.in, got, err, tc.want)
		}
	}
}

func TestParseShardRefusesWhatIsNotAPartOfTheWhole(t *testing.T) {
	for _, in := range []string{
		"", "0/2", "3/2", "1/0", "-1/2", "x/2", "1/x", "1", "1/2/3", "/2", "1/",
		// a number past int parses as the largest int, with an error
		"1/99999999999999999999", "99999999999999999999/9223372036854775807",
	} {
		if got, err := ParseShard(in); err == nil {
			t.Errorf("ParseShard(%q) = %+v, want an error", in, got)
		}
	}
}

// manyKeys is n distinct keys that differ the way real mutants do.
func manyKeys(n int) []Key {
	keys := make([]Key, 0, n)
	for i := range n {
		keys = append(keys, key(fmt.Sprintf("f%d.go", i%3), fmt.Sprintf("Decl%d", i/3), fmt.Sprintf("a%d < b", i), "< -> <="))
	}
	return keys
}

// mutantsOf is a mutant for each key, and two more for every shared-th key (0:
// none), as in real targets, where several mutants can share a key.
func mutantsOf(keys []Key, shared int) []Mutant {
	var all []Mutant
	for i, k := range keys {
		all = append(all, Mutant{Key: k})
		if shared > 0 && i%shared == 0 {
			all = append(all, Mutant{Key: k}, Mutant{Key: k})
		}
	}
	return all
}

// parts is, for each of count parts of a sweep of all, whether a key falls in it.
func parts(all []Mutant, count int) []func(Key) bool {
	in := make([]func(Key) bool, 0, count)
	for index := 1; index <= count; index++ {
		in = append(in, Shard{Index: index, Count: count}.Members(all))
	}
	return in
}

func TestEveryKeyFallsInExactlyOneShard(t *testing.T) {
	// given mutants of 40 keys, and 20 keys that only the survivor list names
	keys := manyKeys(60)
	all := mutantsOf(keys[:40], 10)

	for count := 1; count <= 4; count++ {
		in := parts(all, count)
		for _, k := range keys {
			// then every key, with or without a mutant, falls in exactly one part
			n := 0
			for _, has := range in {
				if has(k) {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%+v is in %d of %d shards, want exactly 1", k, n, count)
			}
		}
	}
}

func TestTheWholeSweepHasEveryKey(t *testing.T) {
	keys := manyKeys(20)
	has := Shard{}.Members(mutantsOf(keys[:10], 0))
	for _, k := range keys {
		if !has(k) {
			t.Errorf("the whole sweep (no -shard) lacks %+v", k)
		}
	}
}

func TestShardsSplitMutantsEvenly(t *testing.T) {
	// given 252 mutants of 210 keys, every tenth key shared by 3 mutants
	all := mutantsOf(manyKeys(210), 10)

	for count := 2; count <= 4; count++ {
		// when they are split into count parts
		sizes := make([]int, count)
		for i, has := range parts(all, count) {
			for _, m := range all {
				if has(m.Key) {
					sizes[i]++
				}
			}
		}

		// then any two parts differ by at most one key's mutants, so the parts' times stay close
		if slices.Max(sizes)-slices.Min(sizes) > 3 {
			t.Errorf("%d parts have %v mutants, want them within 3 of each other", count, sizes)
		}
	}
}

func TestShardSplitDoesNotDependOnTheMutantOrder(t *testing.T) {
	// given mutant lists with shared keys and with one mutant per key
	for _, all := range [][]Mutant{mutantsOf(manyKeys(50), 7), mutantsOf(manyKeys(50), 0)} {
		reversed := slices.Clone(all)
		slices.Reverse(reversed)
		rotated := append(slices.Clone(all[17:]), all[:17]...)

		// when the same mutants come in another order, as from another job
		for count := 2; count <= 3; count++ {
			want := parts(all, count)
			for _, other := range [][]Mutant{reversed, rotated} {
				got := parts(other, count)

				// then every key falls in the same part
				for i := range count {
					for _, m := range all {
						if got[i](m.Key) != want[i](m.Key) {
							t.Errorf("%+v: in part %d/%d = %v after reordering, want %v", m.Key, i+1, count, got[i](m.Key), want[i](m.Key))
						}
					}
				}
			}
		}
	}
}
