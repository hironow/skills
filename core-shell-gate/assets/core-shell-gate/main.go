// Command core-shell-gate checks that the packages named as the core are pure
// (no I/O, clock, randomness, concurrency, package state, or behaviour passed
// in) and that the packages named as the shell make no decision beyond
// plumbing and acting on the core's answers, unless the decision list names it
// with a reason. Its contract is ../../references/tool-contract.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/internal/glossary"
	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/sourcegate"
)

const (
	exitOK        = 0
	exitProblems  = 1
	exitToolError = 2
)

func main() {
	start := time.Now()
	code := realMain(os.Args[1:], os.Stdout, os.Stderr, GoList{}, osFiles{})
	_, _ = fmt.Fprintf(os.Stdout, "core-shell-gate took %s\n", time.Since(start).Round(time.Millisecond))
	os.Exit(code)
}

// realMain is the shell: it reads the flags and the decision list, loads the
// packages, runs the core's check, and prints the verdict.
func realMain(args []string, stdout, stderr io.Writer, loader PackageLoader, lists DecisionListReader) int {
	fs := flag.NewFlagSet("core-shell-gate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	lang := fs.String("lang", "go", "target language: go, ts, js, python, or rust")
	goBin := fs.String("go", "", "the go command to list and build packages (required for -lang go)")
	module := fs.String("module", "", "the module directory the patterns resolve in (required)")
	decisions := fs.String("decisions", "", "the decision list, shell-decisions.txt (required)")
	anchorFile := fs.String("glossary-anchors", "", "optional TSV emitted by lake exe claims anchors")
	var corePatterns, shellPatterns, allow []string
	fs.Func("core", "a Go package pattern or module-relative source file or directory for the core; repeat it for more (at least one)", appendTo(&corePatterns))
	fs.Func("shell", "a Go package pattern or module-relative source file or directory for the shell; repeat it for more (at least one)", appendTo(&shellPatterns))
	fs.Func("allow-import", "an import path the core may use beyond the pure standard library; repeat it for more", appendTo(&allow))
	if err := fs.Parse(args); err != nil {
		return exitToolError
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "core-shell-gate: unexpected argument %q: give each pattern with -core or -shell\n", fs.Arg(0))
		return exitToolError
	}
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"-go", *lang != "go" || *goBin != ""},
		{"-module", *module != ""},
		{"-core", len(corePatterns) > 0},
		{"-shell", len(shellPatterns) > 0},
		{"-decisions", *decisions != ""},
	} {
		if !f.set {
			_, _ = fmt.Fprintf(stderr, "core-shell-gate: %s is required\n", f.name)
			return exitToolError
		}
	}

	text, err := lists.Read(*decisions)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "core-shell-gate: read the decision list: %v\n", err)
		return exitToolError
	}
	listed, err := core.ParseDecisions(text)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "core-shell-gate: %s: %v\n", *decisions, err)
		return exitToolError
	}
	anchors, err := readAnchors(*anchorFile, *module, lists)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "core-shell-gate: %s: %v\n", *anchorFile, err)
		return exitToolError
	}
	result, err := judge(*lang, *module, *goBin, corePatterns, shellPatterns, allow, listed, anchors, loader)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "core-shell-gate: TOOL ERROR: %v\n", err)
		return exitToolError
	}
	for _, p := range result.Problems {
		_, _ = fmt.Fprintln(stdout, p)
	}
	_, _ = fmt.Fprintln(stdout, result.Summary())
	if !result.Passed() {
		_, _ = fmt.Fprintln(stdout, "core-shell-gate: FAILED: move each decision into the core or list it with a reason, and make the core pure")
		return exitProblems
	}
	return exitOK
}

// cleanPatterns writes each package pattern the way go list reports it in
// Match, so ./core/ and ./core are the same pattern. It follows the go
// command: an absolute path is cleaned as a file path; any other pattern gets
// forward slashes with toSlash (filepath.ToSlash: .\core on Windows is
// ./core) and keeps a leading ./.
func cleanPatterns(patterns []string, toSlash func(string) string) []string {
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if filepath.IsAbs(p) {
			out = append(out, filepath.Clean(p))
			continue
		}
		rel, dotSlash := strings.CutPrefix(toSlash(p), "./")
		switch c := path.Clean(rel); {
		case !dotSlash, c == ".":
			out = append(out, c)
		default:
			out = append(out, "./"+c)
		}
	}
	return out
}

func appendTo(list *[]string) func(string) error {
	return func(v string) error {
		*list = append(*list, v)
		return nil
	}
}

func judge(lang, module, goBin string, cores, shells, allow []string, listed []core.Listed, anchors glossary.Registry, loader PackageLoader) (core.Result, error) {
	switch lang {
	case "go":
		pkgs, err := loader.Load(goBin, module, cleanPatterns(cores, filepath.ToSlash), cleanPatterns(shells, filepath.ToSlash))
		if err != nil {
			return core.Result{}, err
		}
		root, err := os.OpenRoot(module)
		if err != nil {
			return core.Result{}, err
		}
		defer func() { _ = root.Close() }()
		sites, err := anchors.GoSites(pkgs, root.FS())
		if err != nil {
			return core.Result{}, err
		}
		return core.Check(core.Input{Packages: pkgs, AllowImports: allow, Listed: listed, AnchorSites: sites}), nil
	case "ts", "js", "python", "rust":
		root, err := os.OpenRoot(module)
		if err != nil {
			return core.Result{}, err
		}
		defer func() { _ = root.Close() }()
		return sourcegate.RunWithAnchors(root.FS(), lang, cleanPatterns(cores, filepath.ToSlash), cleanPatterns(shells, filepath.ToSlash), allow, listed, anchors)
	default:
		return core.Result{}, errors.New("unsupported -lang " + lang)
	}
}
