package sweepcore

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/testrun"
)

func TestOutcomeString(t *testing.T) {
	if Survived.String() != "survived" || Caught.String() != "caught" || Outcome(99).String() != "Outcome(99)" {
		t.Fatalf("unexpected Outcome strings: %q %q %q", Survived, Caught, Outcome(99))
	}
}

func TestSpliceMutantAndApply(t *testing.T) {
	src := SourceFile{Name: "a.go", Src: []byte("a < b")}
	m, err := SpliceMutant(src, 3, 2, "<", "<=", "F", "a < b", "< -> <=", []Edit{{At: 0, Cut: 0, Text: "("}, {At: 5, Cut: 0, Text: ")"}})
	if err != nil {
		t.Fatalf("SpliceMutant: %v", err)
	}
	if string(m.Mutated()) != "(a <= b)" || m.Line != 3 || m.Offset != 2 || m.Operator != "< -> <=" {
		t.Errorf("mutant = %+v, mutated = %q", m, m.Mutated())
	}
	if startM, err := SpliceMutant(SourceFile{Name: "a.go", Src: []byte("<b")}, 1, 0, "<", "<=", "F", "<b", "< -> <=", nil); err != nil || string(startM.Mutated()) != "<=b" {
		t.Errorf("start boundary = %+v, %v", startM, err)
	}
	if endM, err := SpliceMutant(SourceFile{Name: "a.go", Src: []byte("a<")}, 1, 1, "<", "<=", "F", "a<", "< -> <=", nil); err != nil || string(endM.Mutated()) != "a<=" {
		t.Errorf("end boundary = %+v, %v", endM, err)
	}

	for _, bad := range []struct {
		at   int
		from string
	}{
		{-1, "<"},
		{4, "<="},
		{0, "<"},
	} {
		if _, err := SpliceMutant(src, 1, bad.at, bad.from, ">", "F", "a < b", "< -> >", nil); err == nil || !strings.Contains(err.Error(), "is not at offset") {
			t.Errorf("SpliceMutant(%d, %q) = %v, want offset refusal", bad.at, bad.from, err)
		}
	}

	if _, err := SpliceMutant(src, 1, 2, "<", "<=", "F", "a < b", "< -> <=", []Edit{{At: 2, Cut: 2, Text: "X"}}); err == nil {
		t.Error("SpliceMutant accepted an overlapping extra edit")
	}
	if _, err := Apply([]byte("ab"), []Edit{{At: -1, Cut: 1, Text: "X"}}); err == nil {
		t.Error("Apply accepted a negative offset")
	}
}

// This test must not run in parallel: TotalAlloc counts every allocation of
// the process, so another test's would land in the difference.
func TestListingManyMutantsOfALargeFileKeepsNoCopyOfItPerMutant(t *testing.T) {
	// given a 256 KB file, as a generated file with many sites may be
	src := SourceFile{Name: "big.go", Src: []byte("a < b\n" + strings.Repeat("x", 256<<10))}
	budget := 8 * uint64(len(src.Src))
	mutants := make([]Mutant, 0, 1000)

	// when 1000 mutants of it are listed and kept, as a sweep keeps them
	var before, now runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range cap(mutants) {
		m, err := SpliceMutant(src, 1, 2, "<", "<=", "F", "a < b", "< -> <=", []Edit{{At: 0, Text: "("}, {At: 5, Text: ")"}})
		if err != nil {
			t.Fatalf("SpliceMutant: %v", err)
		}
		mutants = append(mutants, m)

		// then together they allocate far less than one copy of the file
		// each; the check stops the loop at the budget, so a regression
		// does not go on to hold hundreds of megabytes
		if i%100 == 99 {
			runtime.ReadMemStats(&now)
			if got := now.TotalAlloc - before.TotalAlloc; got > budget {
				t.Fatalf("listing %d mutants of a %d-byte file allocated %d bytes, over the budget of %d", i+1, len(src.Src), got, budget)
			}
		}
	}
	runtime.ReadMemStats(&now)
	t.Logf("%d mutants of a %d-byte file allocated %d bytes (budget %d)", len(mutants), len(src.Src), now.TotalAlloc-before.TotalAlloc, budget)
	// and each still gives its whole mutated file
	if got := mutants[len(mutants)-1].Mutated(); !bytes.HasPrefix(got, []byte("(a <= b)\n")) || len(got) != len(src.Src)+3 {
		t.Errorf("the last mutant's file starts %q and has %d bytes", got[:min(len(got), 12)], len(got))
	}
}

func TestAMutantsFileIsTheCallersToChange(t *testing.T) {
	// given a mutant of a file
	src := SourceFile{Name: "a.go", Src: []byte("a < b")}
	m, err := SpliceMutant(src, 1, 2, "<", "<=", "F", "a < b", "< -> <=", nil)
	if err != nil {
		t.Fatalf("SpliceMutant: %v", err)
	}

	// when a caller changes the bytes it was given
	first := m.Mutated()
	copy(first, "zzzzzz")

	// then the next call and the source are as they were
	if got := string(m.Mutated()); got != "a <= b" {
		t.Errorf("the next Mutated() is %q, want %q", got, "a <= b")
	}
	if got := string(src.Src); got != "a < b" {
		t.Errorf("the source became %q", got)
	}
}

func TestCheckSourceSizesRefusesSourcesTooLargeToSweep(t *testing.T) {
	tests := []struct {
		name  string
		files []SourceSize
		want  string // a part of the error, or "" for none
	}{
		{"nothing", nil, ""},
		{"a file at the file limit", []SourceSize{{"a.go", MaxSourceFile}}, ""},
		{"a file over the file limit", []SourceSize{{"a.go", 10}, {"gen.go", MaxSourceFile + 1}}, "gen.go is 17 MiB, over the 16 MiB"},
		{"files at the total limit", sizes(16, MaxSourceFile), ""},
		{"files over the total limit, named by the largest", append(sizes(16, MaxSourceFile-1), SourceSize{"big.ts", MaxSourceFile}, SourceSize{"last.ts", 1}), "the largest is big.ts"},
		{"the first of equally large files", append(sizes(16, MaxSourceFile), SourceSize{"z.ts", 1}), "the largest is f0.ts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// when the sizes are checked before reading
			err := CheckSourceSizes(tt.files)

			// then only sources over a limit are refused, naming the largest
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("CheckSourceSizes: %v, want no error", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("CheckSourceSizes: %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestKeyBudgetRefusesExpressionsTooLongToKey(t *testing.T) {
	type spend struct {
		file string
		span int
	}
	tests := []struct {
		name   string
		spends []spend
		want   string // a part of the last error, or "" for none
	}{
		{"nothing", nil, ""},
		{"spans at the limit", []spend{{"a.go", 60}, {"b.go", 40}}, ""},
		{"spans over the limit, named by the file that gives the most", []spend{{"a.go", 30}, {"gen.go", 60}, {"a.go", 11}}, "gen.go gives the most"},
		{"the first of files that give as much", []spend{{"a.go", 51}, {"b.go", 51}}, "a.go gives the most"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// given a budget of 100 bytes
			budget := NewKeyBudget(100)

			// when each mutant's expression span is spent before its key is printed
			var err error
			for _, s := range tt.spends {
				if err != nil {
					t.Fatalf("spent %d of %s after the error %v", s.span, s.file, err)
				}
				err = budget.Spend(s.file, s.span)
			}

			// then only spans over the limit together are refused, naming the
			// file that gives the most
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("Spend: %v, want no error", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("Spend: %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

// sizes is n files named f0.ts, f1.ts, ... of size bytes each.
func sizes(n int, size int64) []SourceSize {
	out := make([]SourceSize, n)
	for i := range out {
		out[i] = SourceSize{Name: fmt.Sprintf("f%d.ts", i), Size: size}
	}
	return out
}

func TestOverrunNamesTheLimitAMutantRunWentPast(t *testing.T) {
	const exceeded = "half 1073741900 2147483648\nexceeded 2147490000 2147483648\n"
	tests := []struct {
		name    string
		res     testrun.Result
		want    string
		wantErr string
	}{
		{"a run inside every limit", testrun.Result{ExitCode: 1}, "", ""},
		{"a run whose output was cut", testrun.Result{OutputCut: true, ExitCode: 1}, "output", ""},
		{"a run its watcher stopped", testrun.Result{Mark: []byte(exceeded), ExitCode: 3}, "memory", ""},
		// the watcher's stop can cut the output too; memory is the cause
		{"a run stopped and cut", testrun.Result{Mark: []byte(exceeded), OutputCut: true, ExitCode: 3}, "memory", ""},
		// half the cap is a warning for the baseline only
		{"process exited after recording an over-cap sample", testrun.Result{Mark: []byte("half 276392264 67108864\n"), ExitCode: 0}, "memory", ""},
		{"sample exactly at cap", testrun.Result{Mark: []byte("half 67108864 67108864\n")}, "", ""},
		{"a mutant run past half the cap", testrun.Result{Mark: []byte("half 1073741900 2147483648\n"), ExitCode: 1}, "", ""},
		{"a run pytest-xdist would split", testrun.Result{Mark: []byte("xdist 8\n"), ExitCode: 3}, "", "PYTEST_ADDOPTS='-n 0'"},
		{"a mark the sweep cannot read", testrun.Result{Mark: []byte("exceeded lots\n"), ExitCode: 3}, "", "memory mark"},
		{"a mark with a negative size", testrun.Result{Mark: []byte("exceeded -1 2147483648\n"), ExitCode: 3}, "", "memory mark"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Overrun(tt.res)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Overrun = %q, %v, want an error containing %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("Overrun = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestCheckBaselineRefusesABaselineNearOrPastALimit(t *testing.T) {
	tests := []struct {
		name    string
		res     testrun.Result
		wantErr string // "" for none
	}{
		{"a baseline inside every limit", testrun.Result{}, ""},
		{"a baseline whose output was cut", testrun.Result{OutputCut: true}, "the unchanged tests wrote more than the 64 MiB of output"},
		{"a baseline past half the cap", testrun.Result{Mark: []byte("half 1073741900 2147483648\n")}, "the unchanged tests used 1025 MiB, more than half of the 2048 MiB memory cap; raise -max-memory"},
		{"a baseline its watcher stopped", testrun.Result{Mark: []byte("half 1073741900 2147483648\nexceeded 2147490000 2147483648\n")}, "the unchanged tests used 2049 MiB, more than half of the 2048 MiB memory cap"},
		{"a baseline pytest-xdist would split", testrun.Result{Mark: []byte("xdist 8\n")}, "pytest-xdist would start 8 processes per run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckBaseline(tt.res)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("CheckBaseline: %v, want none", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("CheckBaseline: %v, want an error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseSizeReadsBytesWithABinarySuffix(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"2147483648", 2 << 30, false},
		{"512K", 512 << 10, false},
		{"64M", 64 << 20, false},
		{"2G", 2 << 30, false},
		{"2g", 2 << 30, false},
		{"0", 0, true},
		{"-1G", 0, true},
		{"1.5G", 0, true},
		{"G", 0, true},
		{"2T", 0, true},
		{"9999999999G", 0, true},
	}
	for _, tt := range tests {
		got, err := ParseSize(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseSize(%q) = %d, %v, want %d (error %v)", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestFitWorkersKeepsTheRunsInsideHalfTheUsableMemory(t *testing.T) {
	const gib = int64(1) << 30
	tests := []struct {
		name        string
		workers     int
		limit       int64
		usable      int64
		want        int
		wantNote    string
		wantErrPart string
	}{
		{"they fit", 4, 2 * gib, 16 * gib, 4, "", ""},
		{"exactly half", 4, 2 * gib, 16*gib + 1, 4, "", ""},
		{"too many", 32, 2 * gib, 16 * gib, 4, "-workers 32 lowered to 4: 4 runs of the 2048 MiB memory cap fit in half of the 16384 MiB usable", ""},
		{"one worker asks for no change", 1, 2 * gib, 16 * gib, 1, "", ""},
		{"usable memory unknown", 8, 2 * gib, 0, 1, "-workers 8 lowered to 1: the usable memory is unknown", ""},
		{"usable memory unknown, one worker", 1, 2 * gib, 0, 1, "", ""},
		{"one cap is over half", 2, 2 * gib, 3800 << 20, 0, "", "3800 MiB usable leaves 1900 MiB for the sweep, less than the 2048 MiB memory cap of one run; rerun with -max-memory 1856M"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, note, err := FitWorkers(tt.workers, tt.limit, tt.usable)
			if tt.wantErrPart != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrPart) {
					t.Fatalf("FitWorkers = %d, %q, %v, want an error containing %q", got, note, err, tt.wantErrPart)
				}
				return
			}
			if err != nil || got != tt.want || note != tt.wantNote {
				t.Fatalf("FitWorkers = %d, %q, %v, want %d, %q", got, note, err, tt.want, tt.wantNote)
			}
		})
	}
}

func TestCgroupMemoryFilesListTheProcessCgroupAndItsAncestors(t *testing.T) {
	tests := []struct {
		name string
		self string // /proc/self/cgroup
		want []string
	}{
		{"cgroup v2 at the root, as in a container", "0::/\n", []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.high"}},
		{"cgroup v2, nested", "0::/user.slice/session-1.scope\n", []string{
			"/sys/fs/cgroup/user.slice/session-1.scope/memory.max", "/sys/fs/cgroup/user.slice/session-1.scope/memory.high",
			"/sys/fs/cgroup/user.slice/memory.max", "/sys/fs/cgroup/user.slice/memory.high",
			"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.high",
		}},
		{"cgroup v1, whose own cgroup a container mounts at the root", "12:pids:/docker/abc\n4:memory:/docker/abc\n1:name=systemd:/docker/abc\n", []string{
			"/sys/fs/cgroup/memory/docker/abc/memory.stat", "/sys/fs/cgroup/memory/docker/memory.stat", "/sys/fs/cgroup/memory/memory.stat",
		}},
		{"cgroup v1 with joined controllers", "5:cpuacct,memory:/a\n", []string{"/sys/fs/cgroup/memory/a/memory.stat", "/sys/fs/cgroup/memory/memory.stat"}},
		{"cgroup v1 at the root", "4:memory:/\n", []string{"/sys/fs/cgroup/memory/memory.stat"}},
		{"no cgroup", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CgroupMemoryFiles([]byte(tt.self)); !slices.Equal(got, tt.want) {
				t.Fatalf("CgroupMemoryFiles = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCgroupMemoryLimitIsTheSmallestLimitSet(t *testing.T) {
	const gib = int64(1) << 30
	tests := []struct {
		name  string
		files map[string]string
		want  int64
	}{
		{"none set", map[string]string{"/sys/fs/cgroup/memory.max": "max\n", "/sys/fs/cgroup/memory.high": "max\n"}, 0},
		{"a max", map[string]string{"/sys/fs/cgroup/memory.max": "4294967296\n"}, 4 * gib},
		{"a lower high in an ancestor", map[string]string{"/sys/fs/cgroup/a/memory.max": "4294967296\n", "/sys/fs/cgroup/memory.high": "2147483648\n"}, 2 * gib},
		{"v1 limit", map[string]string{"/sys/fs/cgroup/memory/memory.stat": "cache 0\nhierarchical_memory_limit 3221225472\nrss 1\n"}, 3 * gib},
		{"v1 unlimited", map[string]string{"/sys/fs/cgroup/memory/memory.stat": "hierarchical_memory_limit 9223372036854771712\n"}, 0},
		{"unreadable values are ignored", map[string]string{"/sys/fs/cgroup/memory.max": "lots\n"}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string][]byte{}
			for k, v := range tt.files {
				files[k] = []byte(v)
			}
			if got := CgroupMemoryLimit(files); got != tt.want {
				t.Fatalf("CgroupMemoryLimit = %d, want %d", got, tt.want)
			}
		})
	}
}
