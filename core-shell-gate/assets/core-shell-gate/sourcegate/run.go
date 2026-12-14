package sourcegate

import (
	"fmt"
	"io/fs"
	"slices"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/internal/glossary"
)

func Run(root fs.FS, lang string, cores, shells, allow []string, listed []core.Listed) (core.Result, error) {
	return RunWithAnchors(root, lang, cores, shells, allow, listed, nil)
}

func RunWithAnchors(root fs.FS, lang string, cores, shells, allow []string, listed []core.Listed, anchors glossary.Registry) (core.Result, error) {
	pure, err := collect(root, cores, lang)
	if err != nil {
		return core.Result{}, err
	}
	shell, err := collect(root, shells, lang)
	if err != nil {
		return core.Result{}, err
	}
	var files []string
	for f := range pure {
		files = append(files, f)
	}
	for f := range shell {
		if pure[f] {
			return core.Result{}, fmt.Errorf("%s in both roles", f)
		}
		files = append(files, f)
	}
	if err := anchors.Unplaced(func(f string) bool { return pure[f] || shell[f] || !judged(f, lang) }); err != nil {
		return core.Result{}, err
	}
	slices.Sort(files)
	report := findings{sql: core.NewSQLMatcher()}
	for _, f := range files {
		src, err := fs.ReadFile(root, f)
		if err != nil {
			return core.Result{}, err
		}
		sites, err := anchors.Sites(f, src, pure[f])
		if err != nil {
			return core.Result{}, err
		}
		report.sites = append(report.sites, sites...)
		if err := report.inspect(f, src, pure, allow); err != nil {
			return core.Result{}, err
		}
	}
	return core.BoundaryResult(report.violations, report.decides, report.calls, report.sites, listed), nil
}
