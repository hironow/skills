package main

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Shard is part Index of Count parts of a sweep, from -shard Index/Count.
// A key falls in one part, so every mutant with that key and every list entry
// naming it fall in the same part, and the parts' verdicts together are the
// whole sweep's. The zero Shard is the whole sweep.
type Shard struct {
	Index, Count int
}

// ParseShard reads "i/n" with 1 <= i <= n.
func ParseShard(s string) (Shard, error) {
	index, count, ok := strings.Cut(s, "/")
	i, errI := strconv.Atoi(index)
	n, errN := strconv.Atoi(count)
	if !ok || errI != nil || errN != nil || i < 1 || i > n {
		return Shard{}, fmt.Errorf("shard %q is not i/n with 1 <= i <= n", s)
	}
	return Shard{Index: i, Count: n}, nil
}

// Members says which keys fall in this part of a sweep of all. The keys of
// all are dealt to the parts in turn, those with the most mutants first, so
// any two parts differ by at most one key's mutants. Keys with as many
// mutants are dealt in the order of their hash, then of their fields, so the
// split does not follow the source and does not depend on the order of all.
// A key no mutant has, such as a stale list entry, falls in the part its hash
// picks. Every part must sweep the same all: the same commit, tool, GOOS,
// GOARCH and build tags.
func (s Shard) Members(all []Mutant) func(Key) bool {
	if s.Count == 0 {
		return func(Key) bool { return true }
	}
	mutants := map[Key]int{}
	for _, m := range all {
		mutants[m.Key]++
	}
	keys := slices.Collect(maps.Keys(mutants))
	slices.SortFunc(keys, func(a, b Key) int {
		return cmp.Or(
			cmp.Compare(mutants[b], mutants[a]),
			cmp.Compare(hash(a), hash(b)),
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Decl, b.Decl),
			cmp.Compare(a.Expr, b.Expr),
			cmp.Compare(a.Operator, b.Operator),
		)
	})
	part := make(map[Key]int, len(keys))
	for i, k := range keys {
		part[k] = i % s.Count
	}
	return func(k Key) bool {
		p, dealt := part[k]
		if !dealt {
			return int64(hash(k))%int64(s.Count) == int64(s.Index-1)
		}
		return p == s.Index-1
	}
}

// hash is the FNV-1a hash of the key as the survivor list writes it.
func hash(k Key) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(line(k)))
	return h.Sum32()
}

func (s Shard) String() string {
	return fmt.Sprintf("%d/%d", s.Index, s.Count)
}
