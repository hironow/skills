package main

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/internal/memwatch"
)

// TestMain stops this package's tests past memwatch.TestLimit. It also
// stands in for the test runners the adapters start, and for the processes
// some of those start (processFakes).
//
// Tests that start the go tool, or start processes and wait on them, live in
// files whose names begin with zz_. go test starts a package's tests in file
// order, so they start last, and the self-sweep runs these tests once per
// mutant with -failfast, which starts no test after the first failure: a
// mutant that a quick test catches then costs none of those runs, if that
// test does not call t.Parallel (a parallel test runs only after every
// sequential one, zz_ files included). Before they moved there, the
// self-sweep took 2.6 times the CPU time.
func TestMain(m *testing.M) {
	memwatch.Start(memwatch.TestLimit)
	if mode := os.Getenv("SWEEP_FAKE_RUNNER"); mode != "" {
		if fake, ok := processFakes[mode]; ok {
			os.Exit(fake())
		}
		os.Exit(fakeRunnerMain(mode, os.Args[1:]))
	}
	if len(os.Args) > 1 && (os.Args[1] == "test" || os.Args[1] == "run" || os.Args[1] == "-m") {
		_, _ = os.Stderr.WriteString("fake runner invoked without SWEEP_FAKE_RUNNER\n")
		os.Exit(2)
	}
	os.Exit(m.Run())
}

// processFakes are the fake processes of the tests that only run on some
// systems, by SWEEP_FAKE_RUNNER mode; those tests' files add them.
var processFakes = map[string]func() int{}

func fakeRunnerMain(mode string, args []string) int {
	if os.Getenv("GOFLAGS") != "" || os.Getenv("MYAPP_SECRET") != "" {
		_, _ = os.Stderr.WriteString("scrubbed variable leaked into child runner\n")
		return 2
	}
	var reportPath, codeFile string
	switch mode {
	case "bun":
		codeFile = filepath.Join("src", "lease.ts")
		for _, a := range args {
			if p, ok := strings.CutPrefix(a, "--reporter-outfile="); ok {
				reportPath = p
			}
		}
	case "pytest":
		codeFile = filepath.Join("pkg", "lease.py")
		for _, a := range args {
			if p, ok := strings.CutPrefix(a, "--junit-xml="); ok {
				reportPath = p
			}
		}
	}
	if wantArg := os.Getenv("SWEEP_EXPECT_ARG"); wantArg != "" && !slices.Contains(args, wantArg) {
		_, _ = os.Stderr.WriteString("missing expected arg " + wantArg + "\n")
		return 2
	}
	if os.Getenv("SWEEP_EXPECT_NO_TARGET") != "" {
		last := args[len(args)-1]
		if !strings.HasPrefix(last, "--") {
			_, _ = os.Stderr.WriteString("unexpected target arg " + last + "\n")
			return 2
		}
	}
	src, err := os.ReadFile(codeFile)
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error())
		return 2
	}
	if strings.Contains(string(src), "HANG") {
		time.Sleep(time.Minute)
	}
	// a run past its memory cap: the watcher writes the mark and stops it
	if strings.Contains(string(src), "GROW") {
		_ = os.WriteFile(os.Getenv(memoryMarkEnv), []byte("exceeded 100 64\n"), 0o600)
		return 3
	}
	if n, err := strconv.Atoi(os.Getenv("SWEEP_FAKE_STDOUT_BYTES")); err == nil {
		_, _ = os.Stdout.WriteString(strings.Repeat("x", n))
	}
	if strings.Contains(string(src), ">=") {
		_ = os.WriteFile(reportPath, []byte(bunFailXML), 0o600)
		return 1
	}
	_ = os.WriteFile(reportPath, []byte(bunPassXML), 0o600)
	return 0
}

func TestCoreFilesImportNoIO(t *testing.T) {
	forbidden := map[string]bool{
		"context":       true,
		"go/build":      true,
		"io":            true,
		"io/fs":         true,
		"net":           true,
		"os":            true,
		"os/exec":       true,
		"path/filepath": true,
		"sync":          true,
	}
	rootCoreFiles := []string{"mutants.go", "survivors.go", "verdict.go", "verdict_junit.go"}
	var filesToCheck []string
	for _, f := range rootCoreFiles {
		if _, err := os.Stat(f); err == nil {
			filesToCheck = append(filesToCheck, f)
		}
	}
	for _, dir := range []string{"sweepcore", "tsmut", "pymut"} {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
				filesToCheck = append(filesToCheck, filepath.Join(dir, e.Name()))
			}
		}
	}
	if len(filesToCheck) == 0 {
		t.Fatal("no core files checked")
	}
	for _, name := range filesToCheck {
		parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range parsed.Imports {
			pkgPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s import %s: %v", name, imp.Path.Value, err)
			}
			if forbidden[pkgPath] || strings.HasSuffix(pkgPath, "/fake") {
				t.Errorf("pure core file %s imports I/O or shell package %q", name, pkgPath)
			}
		}
	}
}

func TestMainWantsEveryFlag(t *testing.T) {
	full := []string{"-go", "/go/bin/go", "-module", "m", "-package", "./p", "-survivors", "s.txt"}
	for i := 0; i < len(full); i += 2 {
		// given every flag but one
		args := append(append([]string{}, full[:i]...), full[i+2:]...)
		var stderr bytes.Buffer

		// when the tool starts
		code := realMain(args, &bytes.Buffer{}, &stderr)

		// then it refuses before running anything, naming the missing flag
		if code != exitToolError {
			t.Errorf("without %s: exit %d, want %d", full[i], code, exitToolError)
		}
		if !strings.Contains(stderr.String(), full[i]) {
			t.Errorf("without %s: stderr %q does not name it", full[i], stderr.String())
		}
	}
}

func TestMainRefusesAnEmptyScrubPrefix(t *testing.T) {
	// given a prefix every variable name starts with
	var stderr bytes.Buffer
	args := []string{"-go", "/go/bin/go", "-module", "m", "-package", "./p", "-survivors", "s.txt", "-scrub-env", ""}

	// when the tool starts
	code := realMain(args, &bytes.Buffer{}, &stderr)

	// then it refuses rather than run the tests with no environment
	if code != exitToolError || !strings.Contains(stderr.String(), "empty prefix") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestMainRefusesAMemoryCapTheMachineCannotHold(t *testing.T) {
	// given a cap far larger than any machine's memory
	args := []string{"-go", "/go/bin/go", "-module", "m", "-package", "./p", "-survivors", "s.txt", "-max-memory", "8000000G"}
	var stderr bytes.Buffer

	// when the tool starts
	code := realMain(args, &bytes.Buffer{}, &stderr)

	// then it refuses before running anything, with a cap that would fit
	if code != exitToolError || !strings.Contains(stderr.String(), "rerun with -max-memory") {
		t.Fatalf("exit %d, stderr %q, want %d and a cap to rerun with", code, stderr.String(), exitToolError)
	}
}

func TestMainRefusesAMemoryCapItCannotRead(t *testing.T) {
	args := []string{"-go", "/go/bin/go", "-module", "m", "-package", "./p", "-survivors", "s.txt", "-max-memory", "lots"}
	var stderr bytes.Buffer
	if code := realMain(args, &bytes.Buffer{}, &stderr); code != exitToolError || !strings.Contains(stderr.String(), "-max-memory") {
		t.Fatalf("exit %d, stderr %q, want %d naming -max-memory", code, stderr.String(), exitToolError)
	}
}

func TestMainLowersWorkersThatDoNotFitInMemory(t *testing.T) {
	// given far more workers than any machine holds runs of the default cap,
	// and a go binary that does not exist, so nothing runs
	args := []string{"-go", filepath.Join(t.TempDir(), "no-go"), "-module", ".", "-package", "./testdata/tiny", "-survivors", "s.txt", "-workers", "1000000"}
	var stderr bytes.Buffer

	// when the tool starts
	realMain(args, &bytes.Buffer{}, &stderr)

	// then it says it lowered the workers before it wires the target
	if !strings.Contains(stderr.String(), "-workers 1000000 lowered to ") {
		t.Fatalf("stderr %q does not name the lowering", stderr.String())
	}
}

func TestUsableMemoryIsKnownWhereTheToolShips(t *testing.T) {
	// the tool reads the memory on the systems it ships to, and on any other
	// says it does not know
	got := usableMemory()
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
		if got < 256<<20 {
			t.Fatalf("usable memory %d bytes, want at least 256 MiB", got)
		}
	default:
		if got != 0 {
			t.Fatalf("usable memory %d bytes on %s, want 0 (unknown)", got, runtime.GOOS)
		}
	}
}

func TestMainRefusesAShardThatIsNotAPartOfTheWhole(t *testing.T) {
	// given a shard past the number of shards
	args := []string{"-go", "/go/bin/go", "-module", "m", "-package", "./p", "-survivors", "s.txt", "-shard", "3/2"}
	var stderr bytes.Buffer

	// when the tool starts
	code := realMain(args, &bytes.Buffer{}, &stderr)

	// then it refuses before running anything, naming the flag
	if code != exitToolError || !strings.Contains(stderr.String(), "-shard") {
		t.Fatalf("exit %d, stderr %q, want %d naming -shard", code, stderr.String(), exitToolError)
	}
}
