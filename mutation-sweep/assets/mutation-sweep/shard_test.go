package main

import (
	"fmt"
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

func TestEveryKeyFallsInExactlyOneShard(t *testing.T) {
	for count := 1; count <= 4; count++ {
		for _, k := range manyKeys(60) {
			in := 0
			for index := 1; index <= count; index++ {
				if (Shard{Index: index, Count: count}).Has(k) {
					in++
				}
			}
			if in != 1 {
				t.Errorf("%+v is in %d of %d shards, want exactly 1", k, in, count)
			}
		}
	}
}

func TestTheWholeSweepHasEveryKey(t *testing.T) {
	for _, k := range manyKeys(20) {
		if !(Shard{}).Has(k) {
			t.Errorf("the whole sweep (no -shard) lacks %+v", k)
		}
	}
}

func TestShardsSplitKeysRoughlyEvenly(t *testing.T) {
	// given many keys split in two
	keys := manyKeys(200)
	first := 0
	for _, k := range keys {
		if (Shard{Index: 1, Count: 2}).Has(k) {
			first++
		}
	}

	// then neither shard gets less than a quarter: the shards' times stay close
	if first < len(keys)/4 || len(keys)-first < len(keys)/4 {
		t.Errorf("shard 1/2 has %d of %d keys, want between a quarter and three quarters", first, len(keys))
	}
}
