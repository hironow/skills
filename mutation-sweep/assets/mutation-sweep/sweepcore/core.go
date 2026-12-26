// Package sweepcore is the language-agnostic functional core of mutation-sweep:
// pure types and functions that describe source files, mutants, survivor lists,
// and run verdicts without performing I/O or calling external tools.
package sweepcore

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

// SourceFile is one source file of the target under the sweep: its path
// relative to the target directory and its bytes.
type SourceFile struct {
	Name string
	Src  []byte
}

// Key names a mutant the way the survivor list does: the file, the top-level
// declaration it sits in, the expression printed on one line, and the operator
// flip ("|| -> &&"). It holds no line number, so a change elsewhere in the
// file does not move it.
type Key struct {
	File     string
	Decl     string
	Expr     string
	Operator string
}

// Mutant is one operator flipped at one site. Offset is where the operator
// starts in the original, and Line is its line, for people reading the report.
type Mutant struct {
	Key
	Line   int
	Offset int
	// src is the original file, shared by every mutant of it and never
	// written; edits are checked and sorted. A mutant keeps no copy of the
	// file, so listing many mutants of a large file stays small.
	src   []byte
	edits []Edit
}

// Mutated is the whole file with only this mutant's site mutated. Each call
// builds new bytes, which the caller may change.
func (m Mutant) Mutated() []byte {
	return assemble(m.src, m.edits)
}

// Outcome is what the tests did to a mutant.
type Outcome int

const (
	// Survived: every test passed with the mutant in place.
	Survived Outcome = iota + 1
	// Caught: at least one test failed (a failed check, a panic, a timeout).
	Caught
)

func (o Outcome) String() string {
	switch o {
	case Survived:
		return "survived"
	case Caught:
		return "caught"
	}
	return fmt.Sprintf("Outcome(%d)", int(o))
}

// Language bundles the pure core rules of one target language: how it lists
// mutants from source bytes, which text around a key's mutant has to change
// for a sweep of the changes to judge it, and how it judges the baseline and
// a mutant run from a captured testrun.Result. None of its functions does I/O.
type Language struct {
	Mutants  func(files []SourceFile) ([]Mutant, error)
	TextOf   func(files []SourceFile) (func(Key) string, error)
	Baseline func(res testrun.Result) error
	Judge    func(res testrun.Result, limit time.Duration) (Outcome, bool, error)
}

// Edit replaces Src[At:At+Cut] with Text.
type Edit struct {
	At   int
	Cut  int
	Text string
}

// SpliceMutant verifies that from sits at offset at of f.Src, records its
// replacement by to alongside any extra edits, and checks the edits. It
// builds no bytes: Mutated does, when called.
func SpliceMutant(f SourceFile, line, at int, from, to, decl, expr, label string, extra []Edit) (Mutant, error) {
	if at < 0 || at+len(from) > len(f.Src) || string(f.Src[at:at+len(from)]) != from {
		return Mutant{}, fmt.Errorf("%s:%d: the operator %s is not at offset %d", f.Name, line, from, at)
	}
	edits, err := checkEdits(f.Src, append([]Edit{{At: at, Cut: len(from), Text: to}}, extra...))
	if err != nil {
		return Mutant{}, fmt.Errorf("%s:%d: %w", f.Name, line, err)
	}
	return Mutant{
		Key: Key{
			File:     f.Name,
			Decl:     decl,
			Expr:     expr,
			Operator: label,
		},
		Line:   line,
		Offset: at,
		src:    f.Src,
		edits:  edits,
	}, nil
}

// Apply makes the edits to src. They must not overlap; an insertion at the
// offset where a replacement starts goes before it.
func Apply(src []byte, edits []Edit) ([]byte, error) {
	sorted, err := checkEdits(src, edits)
	if err != nil {
		return nil, err
	}
	return assemble(src, sorted), nil
}

// checkEdits returns the edits sorted by offset, or an error when two overlap
// or one falls outside src. It does not change edits.
func checkEdits(src []byte, edits []Edit) ([]Edit, error) {
	sorted := slices.Clone(edits)
	slices.SortStableFunc(sorted, func(a, b Edit) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Cut, b.Cut))
	})
	next := 0
	for _, e := range sorted {
		if e.At < next || e.At+e.Cut > len(src) {
			return nil, fmt.Errorf("overlapping edit at offset %d", e.At)
		}
		next = e.At + e.Cut
	}
	return sorted, nil
}

// assemble makes the edits, which checkEdits has sorted and checked, to src.
func assemble(src []byte, sorted []Edit) []byte {
	size := len(src)
	for _, e := range sorted {
		size += len(e.Text) - e.Cut
	}
	var out bytes.Buffer
	out.Grow(size)
	next := 0
	for _, e := range sorted {
		out.Write(src[next:e.At])
		out.WriteString(e.Text)
		next = e.At + e.Cut
	}
	out.Write(src[next:])
	return out.Bytes()
}

// MaxSourceFile and MaxSources bound the sources one sweep reads, so that
// reading and parsing them stays small: a file larger than MaxSourceFile, or
// files larger than MaxSources together, look generated or minified.
const (
	MaxSourceFile = 16 << 20
	MaxSources    = 256 << 20
)

// SourceSize is a source file's name and size in bytes, known before it is
// read.
type SourceSize struct {
	Name string
	Size int64
}

// CheckSourceSizes refuses sources too large to sweep: a file over
// MaxSourceFile, or files over MaxSources together. The error names the
// largest file (the first, if several are as large).
func CheckSourceSizes(files []SourceSize) error {
	if len(files) == 0 {
		return nil
	}
	largest := slices.MaxFunc(files, func(a, b SourceSize) int { return cmp.Compare(a.Size, b.Size) })
	if largest.Size > MaxSourceFile {
		return fmt.Errorf("%s is %s, over the %s a source file may be; it looks generated or minified", largest.Name, mebibytes(largest.Size), mebibytes(MaxSourceFile))
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	if total > MaxSources {
		return fmt.Errorf("the sources are %s together, over the %s a sweep reads; the largest is %s (%s)", mebibytes(total), mebibytes(MaxSources), largest.Name, mebibytes(largest.Size))
	}
	return nil
}

// MaxKeyText bounds the expression text the mutant keys of one sweep hold
// together. A key prints its whole expression, so every operator of one long
// expression, as in generated or minified code, would hold its own copy.
const MaxKeyText = 64 << 20

// KeyBudget adds up the source span of each mutant's expression, file by
// file, before its key is printed, so a mutator stops before the keys grow
// past a limit.
type KeyBudget struct {
	limit  int
	total  int
	byFile map[string]int
	files  []string
}

// NewKeyBudget is a budget of limit bytes.
func NewKeyBudget(limit int) *KeyBudget {
	return &KeyBudget{limit: limit, byFile: map[string]int{}}
}

// Spend adds the span of one expression in file. Once the spans together
// pass the limit, it returns an error that names the file that gives the
// most; the first of files that give as much.
func (b *KeyBudget) Spend(file string, span int) error {
	if _, seen := b.byFile[file]; !seen {
		b.files = append(b.files, file)
	}
	b.byFile[file] += span
	b.total += span
	if b.total <= b.limit {
		return nil
	}
	most := b.files[0]
	for _, f := range b.files[1:] {
		if b.byFile[f] > b.byFile[most] {
			most = f
		}
	}
	return fmt.Errorf("the mutants' keys would print more than %s of expressions together; %s gives the most (%s): it looks generated or minified", mebibytes(int64(b.limit)), most, mebibytes(int64(b.byFile[most])))
}

// mebibytes writes n bytes in MiB, rounded up.
func mebibytes(n int64) string {
	return fmt.Sprintf("%d MiB", (n+1<<20-1)>>20)
}

// OutputCap is the most the sweep keeps of one run's stdout, of its stderr,
// and of its report, so a run that writes without end costs bounded memory.
const OutputCap = 64 << 20

// Overrun names the limit the sweep sets on every run that a mutant's run res
// went past: "memory" when its watcher stopped it at the memory cap, "output"
// when it wrote more than OutputCap, or "" when it stayed inside them. A run
// that went past one is caught, since the mutant made the tests do what they
// may not; its report is not read. It is an error when the run cannot be
// judged: its mark is unreadable, or pytest-xdist would split it.
func Overrun(res testrun.Result) (string, error) {
	m, err := parseMark(res.Mark)
	switch {
	case err != nil:
		return "", err
	case m.xdist > 0:
		return "", xdistError(m.xdist)
	case m.exceeded:
		return "memory", nil
	case res.OutputCut:
		return "output", nil
	}
	return "", nil
}

// CheckBaseline refuses a baseline run res near or past a limit: no mutant can
// be judged against tests that use more than half the memory cap, whose output
// was cut, or that pytest-xdist would split.
func CheckBaseline(res testrun.Result) error {
	m, err := parseMark(res.Mark)
	switch {
	case err != nil:
		return err
	case m.xdist > 0:
		return xdistError(m.xdist)
	case m.half || m.exceeded:
		return fmt.Errorf("the unchanged tests used %s, more than half of the %s memory cap; raise -max-memory", mebibytes(m.used), mebibytes(m.limit))
	case res.OutputCut:
		return fmt.Errorf("the unchanged tests wrote more than the %d MiB of output the sweep keeps of a run", OutputCap>>20)
	}
	return nil
}

func xdistError(n int) error {
	return fmt.Errorf("pytest-xdist would start %d processes per run, each with its own memory, more than one cap covers; run the sweep with PYTEST_ADDOPTS='-n 0' (add '--dist no' if your ini sets --dist)", n)
}

// mark is what a run's memory watcher wrote, one line per event: "half <used>
// <cap>" when the run first used more than half the cap, "exceeded <used>
// <cap>" before it stopped the run, and "xdist <n>" when pytest-xdist would
// start n processes.
type mark struct {
	used, limit    int64
	half, exceeded bool
	xdist          int
}

func parseMark(b []byte) (mark, error) {
	var m mark
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		bad := fmt.Errorf("unreadable memory mark %q", strings.TrimSpace(line))
		switch {
		case (f[0] == "half" || f[0] == "exceeded") && len(f) == 3:
			used, errUsed := strconv.ParseInt(f[1], 10, 64)
			limit, errLimit := strconv.ParseInt(f[2], 10, 64)
			if errUsed != nil || errLimit != nil || used < 0 || limit < 0 {
				return mark{}, bad
			}
			m.used, m.limit = max(m.used, used), limit
			m.half = m.half || f[0] == "half"
			m.exceeded = m.exceeded || f[0] == "exceeded" || used > limit
		case f[0] == "xdist" && len(f) == 2:
			n, err := strconv.Atoi(f[1])
			if err != nil {
				return mark{}, bad
			}
			m.xdist = n
		default:
			return mark{}, bad
		}
	}
	return m, nil
}

// DefaultMemoryCap is the memory one run of the tests may use when the sweep
// is not given another cap. It is fixed, so a verdict depends on neither the
// workers nor the machine.
const DefaultMemoryCap = 2 << 30

// ParseSize reads a size in bytes, with an optional K, M or G suffix for KiB,
// MiB or GiB. It must be above 0.
func ParseSize(s string) (int64, error) {
	num, shift := s, 0
	if s != "" {
		switch s[len(s)-1] {
		case 'K', 'k':
			shift = 10
		case 'M', 'm':
			shift = 20
		case 'G', 'g':
			shift = 30
		}
	}
	if shift > 0 {
		num = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt64>>shift {
		return 0, fmt.Errorf("size %q: want a whole number of bytes above 0, with an optional K, M or G suffix", s)
	}
	return n << shift, nil
}

// FitWorkers lowers workers so that the runs in flight, each allowed limit
// bytes, fit in half of usable bytes of memory; usable 0 means unknown, and
// then one run at a time. It returns the workers to use and, when it lowered
// them, a note that says why. It is an error when one run's cap alone does not
// fit, and the error names a cap that would.
func FitWorkers(workers int, limit, usable int64) (int, string, error) {
	asked := max(workers, 1)
	if usable <= 0 {
		if asked > 1 {
			return 1, fmt.Sprintf("-workers %d lowered to 1: the usable memory is unknown", asked), nil
		}
		return 1, "", nil
	}
	share := usable / 2
	if limit > share {
		return 0, "", fmt.Errorf("%s usable leaves %s for the sweep, less than the %s memory cap of one run; rerun with -max-memory %dM",
			mebibytes(usable), mebibytes(share), mebibytes(limit), share>>26<<6)
	}
	fit := asked
	for int64(fit)*limit > share {
		fit--
	}
	if fit < asked {
		return fit, fmt.Sprintf("-workers %d lowered to %d: %d runs of the %s memory cap fit in half of the %s usable", asked, fit, fit, mebibytes(limit), mebibytes(usable)), nil
	}
	return fit, "", nil
}

// CgroupMemoryFiles lists the files that may set a memory limit on this
// process, given /proc/self/cgroup, for its cgroup and every ancestor: for
// cgroup v2 ("0::<path>"), memory.max and memory.high; for cgroup v1, the
// memory controller's memory.stat. The ancestors matter in a container too:
// there the process's own cgroup is mounted at the root, so the path
// /proc/self/cgroup names may not exist.
func CgroupMemoryFiles(self []byte) []string {
	var out []string
	for line := range strings.Lines(string(self)) {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		switch {
		case parts[0] == "0" && parts[1] == "":
			for _, dir := range cgroupAncestors(parts[2]) {
				base := path.Join("/sys/fs/cgroup", dir)
				out = append(out, base+"/memory.max", base+"/memory.high")
			}
		case slices.Contains(strings.Split(parts[1], ","), "memory"):
			for _, dir := range cgroupAncestors(parts[2]) {
				out = append(out, path.Join("/sys/fs/cgroup/memory", dir, "memory.stat"))
			}
		}
	}
	return out
}

// cgroupAncestors is dir and each of its ancestors, up to the root.
func cgroupAncestors(dir string) []string {
	out := []string{dir}
	for dir != "/" && dir != "." {
		dir = path.Dir(dir)
		out = append(out, dir)
	}
	return out
}

// CgroupMemoryLimit is the smallest memory limit the cgroup files set, given
// their contents by path, or 0 when none sets one: "max" in cgroup v2 and the
// near-MaxInt64 "unlimited" of cgroup v1 set none.
func CgroupMemoryLimit(files map[string][]byte) int64 {
	var least int64
	take := func(s string) {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil || n <= 0 || n >= 1<<62 {
			return
		}
		if least == 0 || n < least {
			least = n
		}
	}
	for name, b := range files {
		if !strings.HasSuffix(name, "/memory.stat") {
			take(string(b))
			continue
		}
		for line := range strings.Lines(string(b)) {
			if v, ok := strings.CutPrefix(line, "hierarchical_memory_limit "); ok {
				take(v)
			}
		}
	}
	return least
}
