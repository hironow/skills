package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goccy/go-json/jsontext"
	json "github.com/goccy/go-json/v2"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

// GoList is the PackageLoader that runs `go list -export` once, then
// type-checks each matched package against the export data of what it
// imports, for the architecture the go command builds for.
type GoList struct{}

// listedPackage is one package as `go list -json` reports it.
type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	CgoFiles   []string
	Export     string
	ImportMap  map[string]string
	DepOnly    bool
	Standard   bool
	Match      []string
	Error      *struct{ Err string }
	DepsErrors []*struct{ Err string }
}

// Load implements PackageLoader.
func (GoList) Load(goBin, module string, corePatterns, shellPatterns []string) (core.Packages, error) {
	for _, p := range corePatterns {
		if slices.Contains(shellPatterns, p) {
			return core.Packages{}, fmt.Errorf("pattern %s is given as both -core and -shell", p)
		}
	}
	goarch, err := runGo(goBin, module, "env", "GOARCH")
	if err != nil {
		return core.Packages{}, err
	}
	sizes := types.SizesFor("gc", strings.TrimSpace(string(goarch)))
	if sizes == nil {
		return core.Packages{}, fmt.Errorf("go env GOARCH is %q, which go/types does not know", strings.TrimSpace(string(goarch)))
	}
	// The packages are judged as a build without cgo, so files behind a cgo
	// build constraint are the same on every machine (cgo is on by default on
	// a native Linux with a C compiler, off when cross-compiling). The first
	// two listings compile nothing, so a cgo package or a bad pattern is
	// refused before anything builds.
	if err := refuseCgo(goBin, module, corePatterns, shellPatterns); err != nil {
		return core.Packages{}, err
	}
	if _, _, err := listPackages(goBin, module, []string{"CGO_ENABLED=0"}, corePatterns, shellPatterns, "-json=ImportPath,Match,Error"); err != nil {
		return core.Packages{}, err
	}
	all, targets, err := listPackages(goBin, module, []string{"CGO_ENABLED=0"}, corePatterns, shellPatterns, "-export", "-deps", "-json=ImportPath,Dir,GoFiles,Export,ImportMap,DepOnly,Standard,Match,Error,DepsErrors")
	if err != nil {
		return core.Packages{}, err
	}
	// go list gives each package's Dir as an absolute path, so the module
	// directory must be one too before the file names are made relative.
	root, err := filepath.Abs(module)
	if err != nil {
		return core.Packages{}, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return core.Packages{}, err
	}
	exports := map[string]string{}
	loaded := core.Packages{Fset: token.NewFileSet(), Standard: map[string]bool{}}
	for _, p := range all {
		exports[p.ImportPath] = p.Export
		loaded.Standard[p.ImportPath] = p.Standard
	}
	gc := importer.ForCompiler(loaded.Fset, "gc", func(path string) (io.ReadCloser, error) {
		if exports[path] == "" {
			return nil, fmt.Errorf("go list gave no export data for %s", path)
		}
		return os.Open(exports[path])
	})
	for _, p := range targets {
		pkg, err := typeCheck(loaded.Fset, root, p, importMapped{gc, p.ImportMap}, sizes)
		if err != nil {
			return core.Packages{}, err
		}
		if matchesAny(p, corePatterns) {
			loaded.Core = append(loaded.Core, pkg)
		} else {
			loaded.Shell = append(loaded.Shell, pkg)
		}
	}
	return loaded, nil
}

// refuseCgo refuses a package the patterns match that has a cgo file. It lists
// with cgo on: with it off, as when GOOS names another system, go list moves a
// cgo file to IgnoredGoFiles and the package would pass unread. It looks at
// nothing else, since a package that fails to load only with cgo on (no file
// left, say) loads in the build the gate judges.
func refuseCgo(goBin, module string, corePatterns, shellPatterns []string) error {
	out, err := runGoEnv(goBin, module, []string{"CGO_ENABLED=1"}, slices.Concat([]string{"list", "-e", "-json=ImportPath,CgoFiles"}, corePatterns, shellPatterns)...)
	if err != nil {
		return err
	}
	listed, err := decodeListed(out)
	if err != nil {
		return err
	}
	for _, p := range listed {
		if len(p.CgoFiles) > 0 {
			return fmt.Errorf("package %s uses cgo, which the gate does not read", p.ImportPath)
		}
	}
	return nil
}

// listPackages runs go list with the flags on the patterns, with env added to
// the environment, and returns every package it reports and the ones the
// patterns matched, checked by matched.
func listPackages(goBin, module string, env, corePatterns, shellPatterns []string, flags ...string) (all, targets []listedPackage, err error) {
	out, err := runGoEnv(goBin, module, env, slices.Concat([]string{"list", "-e"}, flags, corePatterns, shellPatterns)...)
	if err != nil {
		return nil, nil, err
	}
	if all, err = decodeListed(out); err != nil {
		return nil, nil, err
	}
	if targets, err = matched(all, corePatterns, shellPatterns); err != nil {
		return nil, nil, err
	}
	return all, targets, nil
}

func runGo(goBin, dir string, args ...string) ([]byte, error) {
	return runGoEnv(goBin, dir, nil, args...)
}

// runGoEnv runs the go command in dir with env added to this process's
// environment, and returns its standard output.
func runGoEnv(goBin, dir string, env []string, args ...string) ([]byte, error) {
	// goBin is the go command the caller resolved; args are this file's own go env and
	// go list arguments with the patterns the gate was given. No shell.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd := exec.Command(goBin, args...)
	cmd.Dir = dir
	// Environ, while Env is still nil, is this process's environment with PWD
	// set to dir, as os/exec gives a command with no Env of its own. With the
	// inherited PWD, go takes a PWD that reaches dir through a symlink as
	// dir's path, and refuses an absolute pattern written the way -module is.
	cmd.Env = append(cmd.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func decodeListed(out []byte) ([]listedPackage, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	var all []listedPackage
	for {
		var p listedPackage
		err := json.UnmarshalDecode(dec, &p)
		if errors.Is(err, io.EOF) {
			return all, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read the go list output: %w", err)
		}
		all = append(all, p)
	}
}

// matched picks the packages the patterns name, in go list's order, which puts
// a package after what it imports. It refuses a package that failed to load,
// a package both roles match, and a pattern nothing matches.
func matched(all []listedPackage, corePatterns, shellPatterns []string) ([]listedPackage, error) {
	var targets []listedPackage
	seen := map[string]bool{}
	for _, p := range all {
		if p.DepOnly {
			continue
		}
		if p.Error != nil {
			return nil, fmt.Errorf("package %s: %s", p.ImportPath, p.Error.Err)
		}
		isCore := matchesAny(p, corePatterns)
		isShell := matchesAny(p, shellPatterns)
		if isCore && isShell {
			return nil, fmt.Errorf("package %s is matched by both -core and -shell", p.ImportPath)
		}
		for _, m := range p.Match {
			seen[m] = true
		}
		targets = append(targets, p)
	}
	for _, p := range targets {
		if len(p.DepsErrors) > 0 {
			return nil, fmt.Errorf("package %s: a dependency failed to load: %s", p.ImportPath, p.DepsErrors[0].Err)
		}
	}
	for _, pattern := range slices.Concat(corePatterns, shellPatterns) {
		if !seen[pattern] {
			return nil, fmt.Errorf("pattern %s matches no package", pattern)
		}
	}
	return targets, nil
}

// matchesAny reports whether one of the patterns go list matched p with is
// among patterns.
func matchesAny(p listedPackage, patterns []string) bool {
	return slices.ContainsFunc(p.Match, func(m string) bool { return slices.Contains(patterns, m) })
}

func typeCheck(fset *token.FileSet, root string, p listedPackage, imp types.Importer, sizes types.Sizes) (core.Package, error) {
	pkg := core.Package{Path: p.ImportPath, Info: core.NewInfo()}
	dir, err := filepath.EvalSymlinks(p.Dir)
	if err != nil {
		return core.Package{}, err
	}
	var syntax []*ast.File
	for _, name := range p.GoFiles {
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return core.Package{}, err
		}
		rel, err := filepath.Rel(root, filepath.Join(dir, name))
		if err != nil {
			return core.Package{}, err
		}
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
		if err != nil {
			return core.Package{}, fmt.Errorf("package %s: %w", p.ImportPath, err)
		}
		pkg.Files = append(pkg.Files, core.File{Name: rel, Syntax: f, Source: src})
		syntax = append(syntax, f)
	}
	conf := types.Config{Importer: imp, Sizes: sizes}
	if pkg.Types, err = conf.Check(p.ImportPath, fset, syntax, pkg.Info); err != nil {
		return core.Package{}, fmt.Errorf("package %s: %w (build the gate with the same Go as -go if the export data does not read)", p.ImportPath, err)
	}
	return pkg, nil
}

// importMapped resolves an import the way go list resolved it for one package
// (vendoring), then hands it to the export data importer.
type importMapped struct {
	gc        types.Importer
	importMap map[string]string
}

func (m importMapped) Import(path string) (*types.Package, error) {
	if to, ok := m.importMap[path]; ok {
		path = to
	}
	return m.gc.Import(path)
}
