package main

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
)

// Shard is part Index of Count parts of a sweep, from -shard Index/Count.
// A key's hash picks its part, so every mutant with that key and every list
// entry naming it fall in the same part, and the parts' verdicts together are
// the whole sweep's. The zero Shard is the whole sweep.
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

// Has says whether k falls in this part.
func (s Shard) Has(k Key) bool {
	if s.Count == 0 {
		return true
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(line(k)))
	return int64(h.Sum32())%int64(s.Count) == int64(s.Index-1)
}

func (s Shard) String() string {
	return fmt.Sprintf("%d/%d", s.Index, s.Count)
}
