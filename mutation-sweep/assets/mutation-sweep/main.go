// Command mutation-sweep flips each comparison and logical operator (plus Go
// Before/After time boundaries, ! negations, Equal calls, builtin min/max and
// whole conditions of if, for and switch cases, TypeScript/JavaScript ! and
// Python not negations, TypeScript/JavaScript Math.min/Math.max and whole
// conditions of if, while and for, and Python membership/identity operators,
// builtin min/max and whole conditions of if, elif and while) in a Go,
// TypeScript/JavaScript, or Python decision package's non-test files, one
// site at a time, runs the package's tests against each mutant, and holds the
// mutants they do not catch to a list of survivors with reasons. Its contract
// is ../../references/tool-contract.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/hironow/skills/mutation-sweep/assets/mutation-sweep/sweepcore"
)

// runLimit is how long one run of the target's tests may take. A mutant that
// loops forever is stopped by it; the report names the mutants it caught.
const runLimit = 2 * time.Minute

func main() { os.Exit(realMain(os.Args[1:], os.Stdout, os.Stderr)) }

// sweepContext ends when the sweep gets one of stopSignals. The sweep then
// stops the runs in flight and starts no new one, instead of dying with them
// still running.
func sweepContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), stopSignals...)
}

type wiredTarget struct {
	lang    Language
	runner  TestRunner
	sources func(dir string) ([]SourceFile, error)
}

// realMain is the wiring: it reads the flags, selects the language's pure core
// and adapters, reads the target's source files and the survivor list, and runs
// the sweep.
func realMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mutation-sweep", flag.ContinueOnError)
	fs.SetOutput(stderr)
	langFlag := fs.String("lang", "go", "target language: go, ts (or js), python")
	goBin := fs.String("go", "", "the go binary to run the tests with (required for -lang go)")
	bunBin := fs.String("bun", "", "the bun binary to run the tests with (required for -lang ts or js)")
	uvBin := fs.String("uv", "", "the uv binary to run `uv run --no-sync pytest` with (for -lang python)")
	pyBin := fs.String("python", "", "the python binary to run `<python> -m pytest` with when -uv is not set (for -lang python)")
	module := fs.String("module", "", "the module or project root directory tests run in (required)")
	pkg := fs.String("package", "", "the package or source directory to sweep, relative to -module (required)")
	testsPath := fs.String("tests", "", "optional test file or directory relative to -module (for ts/js and python split layouts)")
	survivors := fs.String("survivors", "", "the survivor list (required)")
	baseDir := fs.String("base", "", "a directory with the swept package as it was before a change: judge only what differs from it (Go: by declaration, else by file)")
	workers := fs.Int("workers", 1, "how many mutants to judge at once; the report does not depend on it; lowered so the runs fit in half the memory")
	maxMemory := int64(sweepcore.DefaultMemoryCap)
	fs.Func("max-memory", "the memory one run of the tests may use, in bytes with an optional K, M or G suffix (default 2G); a run past it is stopped", func(s string) error {
		n, err := sweepcore.ParseSize(s)
		maxMemory = n
		return err
	})
	var shard Shard
	fs.Func("shard", "sweep only part i of n, as i/n: the mutants and survivor-list entries whose key is dealt to it; the n parts together judge like the whole sweep", func(s string) error {
		var err error
		shard, err = ParseShard(s)
		return err
	})
	var scrub []string
	fs.Func("scrub-env", "drop every environment variable whose name starts with this prefix before running the tests; repeat it for more prefixes (GOFLAGS and GOGC are always dropped)", func(prefix string) error {
		if prefix == "" {
			return errors.New("an empty prefix would drop every variable")
		}
		scrub = append(scrub, prefix)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	for _, f := range []struct{ name, value string }{
		{"-module", *module}, {"-package", *pkg}, {"-survivors", *survivors},
	} {
		if f.value == "" {
			_, _ = fmt.Fprintf(stderr, "mutation-sweep: %s is required\n", f.name)
			return exitToolError
		}
	}

	fitted, note, err := sweepcore.FitWorkers(*workers, maxMemory, usableMemory())
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: %v\n", err)
		return exitToolError
	}
	if note != "" {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: %s\n", note)
	}

	moduleDir, err := filepath.Abs(*module)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: %v\n", err)
		return exitToolError
	}
	pkgDir := filepath.Join(moduleDir, *pkg)
	wired, err := wireTarget(*langFlag, moduleDir, *pkg, *testsPath, *goBin, *bunBin, *uvBin, *pyBin, scrub, maxMemory)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: %v\n", err)
		return exitToolError
	}
	files, err := wired.sources(pkgDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: %v\n", err)
		return exitToolError
	}
	var base []SourceFile
	if *baseDir != "" {
		if base, err = wired.sources(*baseDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "mutation-sweep: -base: %v\n", err)
			return exitToolError
		}
	}
	text, err := os.ReadFile(*survivors)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: read the survivor list: %v\n", err)
		return exitToolError
	}
	expected, err := ParseSurvivors(text)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutation-sweep: %s: %v\n", *survivors, err)
		return exitToolError
	}

	sweep := Sweep{
		Lang:       wired.lang,
		Runner:     wired.runner,
		PackageDir: pkgDir,
		Out:        stdout,
		Workers:    fitted,
		Limit:      runLimit,
		Base:       base,
		Shard:      shard,
	}
	ctx, stop := sweepContext()
	defer stop()
	start := time.Now()
	code := sweep.Run(ctx, files, expected)
	_, _ = fmt.Fprintf(stdout, "mutation sweep took %s\n", time.Since(start).Round(time.Second))
	return code
}

func wireTarget(langName, moduleDir, pkg, testsPath, goBin, bunBin, uvBin, pyBin string, scrub []string, maxMemory int64) (wiredTarget, error) {
	env := os.Environ()
	switch langName {
	case "go":
		if goBin == "" {
			return wiredTarget{}, errors.New("-go is required")
		}
		importPath, name, err := goPackageOf(goBin, moduleDir, pkg, childEnvironment(env, scrub))
		if err != nil {
			return wiredTarget{}, err
		}
		return wiredTarget{
			lang: GoLanguage(),
			runner: GoTest{
				Go: goBin, Dir: moduleDir, Package: pkg, Env: env, Scrub: scrub, Timeout: runLimit,
				MemoryCap: maxMemory, ImportPath: importPath, Name: name,
			},
			sources: SourceFiles,
		}, nil
	case "ts", "typescript", "js", "javascript":
		if bunBin == "" {
			return wiredTarget{}, errors.New("-bun is required for -lang " + langName)
		}
		return wiredTarget{
			lang:    TSLanguage(),
			runner:  BunTest{Bun: bunBin, Dir: moduleDir, Package: pkg, TestTarget: testsPath, Env: env, Scrub: scrub, Timeout: runLimit, MemoryCap: maxMemory},
			sources: TSSourceFiles,
		}, nil
	case "python", "py":
		if uvBin == "" && pyBin == "" {
			return wiredTarget{}, errors.New("-uv or -python is required for -lang " + langName)
		}
		return wiredTarget{
			lang:    PythonLanguage(),
			runner:  Pytest{UV: uvBin, Python: pyBin, Dir: moduleDir, Package: pkg, TestDir: testsPath, Env: env, Scrub: scrub, Timeout: runLimit, MemoryCap: maxMemory},
			sources: PythonSourceFiles,
		}, nil
	default:
		return wiredTarget{}, fmt.Errorf("unsupported -lang %q (want go, ts, js, or python)", langName)
	}
}
