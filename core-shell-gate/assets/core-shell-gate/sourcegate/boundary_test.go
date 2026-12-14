package sourcegate

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/internal/memwatch"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

func TestMain(m *testing.M) {
	memwatch.Start(memwatch.TestLimit)
	os.Exit(m.Run())
}

func TestDecisionListRatchet(t *testing.T) {
	for _, tc := range []struct{ lang, ext, pure, thin, body string }{
		{"ts", "ts", "export const ok = (n: number) => n > 0", "import {ok as decide} from '../domain/rule'", "export function run(n: number) {return decide(n) && n > 9}"},
		{"js", "jsx", "export function ok(n) {return n > 0}", "import * as rule from '../domain/rule'", "export function run(n) {return rule.ok(n) && n > 9}"},
		{"python", "py", "def ok(n):\n    return n > 0", "from domain.rule import ok as decide", "def run(n):\n    return decide(n) and n > 9"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			sources := fstest.MapFS{"domain/rule." + tc.ext: {Data: []byte(tc.pure)}, "app/main." + tc.ext: {Data: []byte(tc.thin + "\n" + tc.body)}, "app/tests/skip." + tc.ext: {Data: []byte("invalid #$")}}
			run := func(list []core.Listed) core.Result {
				t.Helper()
				r, err := Run(sources, tc.lang, []string{"domain"}, []string{"app"}, nil, list)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			r := run(nil)
			if r.CoreViolations != 0 || len(r.Problems) != 2 || r.ShellDecisions != 2 {
				t.Fatalf("%+v", r)
			}
			var listed []core.Listed
			for _, msg := range r.Problems {
				key, _, ok := strings.Cut(strings.TrimPrefix(msg, "PROBLEM: "), " is a shell decision")
				if !ok {
					t.Fatal(msg)
				}
				rows, err := core.ParseDecisions([]byte(key + "\ttransport policy"))
				if err != nil {
					t.Fatal(err)
				}
				listed = append(listed, rows...)
			}
			if r := run(listed); !r.Passed() {
				t.Fatal(r)
			}
			sources["app/main."+tc.ext].Data = []byte(tc.thin)
			if r := run(listed); r.Passed() || len(r.Problems) != 3 {
				t.Fatal(r)
			}
		})
	}
}

func TestViolationsAndInvalidSource(t *testing.T) {
	for _, tc := range []struct{ lang, ext, src string }{
		{"python", ".py", "import os\ndef ok():\n    print('clock')\n    return 1 < 2"},
		{"ts", ".tsx", "import fs from 'node:fs'; export const ok = () => { Date.now(); return 1 < 2 }"},
		{"js", ".mjs", "import fs from 'node:fs'; export const ok = () => { Math.random(); return 1 < 2 }"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			file := "core" + tc.ext
			sources := fstest.MapFS{file: {Data: []byte(tc.src)}, "app" + tc.ext: {Data: []byte("if (")}}
			run := func(shell string) (core.Result, error) {
				return Run(sources, tc.lang, []string{file}, []string{shell}, nil, nil)
			}
			for _, shell := range []string{"app" + tc.ext, "missing", file} {
				if _, err := run(shell); err == nil {
					t.Fatalf("%s: wanted tool error", shell)
				}
			}
			sources["app"+tc.ext].Data = nil
			r, err := run("app" + tc.ext)
			if err != nil || r.CoreViolations != 2 || len(r.Problems) != 3 {
				t.Fatalf("%+v %v", r, err)
			}
		})
	}
}

func TestCoreImportBindings(t *testing.T) {
	for _, tc := range []struct {
		name, lang, file, shell, domain, body string
		problem                               bool
	}{
		{"local answer", "ts", "core.ts", "app.ts", "export const ok=(n:number)=>n>0", "import {ok} from './core'; export function run(n:number){const allowed=ok(n); if(allowed)return n}", false},
		{"local answer", "python", "core.py", "app.py", "def ok(n): return n>0", "from core import ok\ndef run(n):\n    allowed=ok(n)\n    if allowed: return n", false},
		{"changed answer", "python", "core.py", "app.py", "def ok(n): return n>0", "from core import ok\ndef run(n):\n    allowed=ok(n)\n    allowed=n\n    if allowed: return n", true},
		{"cjs namespace", "js", "src/core.cjs", "app.cjs", "exports.ok=n=>n>0", "const domain=require('./src/core.cjs'); module.exports=n=>domain.ok(n)", false},
		{"cjs destructure", "js", "src/core.cjs", "app.cjs", "exports.ok=n=>n>0", "const {ok: decide}=require('./src/core.cjs'); module.exports=n=>decide(n)", false},
		{"shadowed", "ts", "src/core.ts", "app.ts", "export function ok(n:number){return n>0}", "import {ok} from './src/core'; export function run(ok: () => boolean){return ok()}", true},
		{"relative", "python", "src/core.py", "src/app.py", "def ok(n): return n>0", "from . import core\ndef run(n):\n    if core.ok(n): return n", false},
		{"dotted", "python", "src/core.py", "app.py", "def ok(n): return n>0", "import src.core\ndef run(n): return src.core.ok(n)", false},
		{"shadowed", "python", "src/core.py", "app.py", "def ok(n): return n>0", "from src.core import ok\ndef run(ok): return ok()", true},
		{"unrelated", "js", "src/core.js", "app.js", "export function ok(n){return n>0}", "import {ok} from './other/core'; export function run(n){return ok(n)}", true},
	} {
		t.Run(tc.lang+"/"+tc.name, func(t *testing.T) {
			sources := fstest.MapFS{tc.file: {Data: []byte(tc.domain)}, tc.shell: {Data: []byte(tc.body)}}
			r, err := Run(sources, tc.lang, []string{tc.file}, []string{tc.shell}, nil, nil)
			if err != nil || r.Passed() == tc.problem {
				t.Fatalf("%+v, %v", r, err)
			}
		})
	}
}

func TestImportBoundariesAndLoopCondition(t *testing.T) {
	for _, tc := range []struct{ name, lang, coreFile, coreSrc, shellFile, shellSrc, extra, allow, want string }{
		{"mixed imports", "python", "pkg/main.py", "from pkg import rules, adapter\ndef ok(n): return adapter.save(n) and rules.ok(n)", "app.py", "from pkg.main import ok\ndef run(n): return ok(n)", "pkg/rules.py", "", "core import"},
		{"rebound import", "python", "domain.py", "def decide(n): return n>0", "app.py", "from domain import decide\nfrom adapter import decide\ndef run(n): return decide(n)", "", "", "no shell package calls"},
		{"condition", "ts", "domain.ts", "export const ok=(n:number)=>n>0", "app.ts", "import {ok} from './domain'; function run(n:number,retry:boolean) {do {ok(n)} while(retry)}", "", "", "retry\tbranch"},
		{"post-test write", "js", "domain.js", "export const ok=n=>n>0", "app.js", "import {ok} from './domain'; function run(n,override){let retry=ok(n); do {retry=override} while(retry)}", "", "", "retry\tbranch"},
		{"selected require", "js", "domain.cjs", "const limit=require('./limit.cjs');exports.ok=n=>n>limit.n", "app.cjs", "const domain=require('./domain.cjs');domain.ok(1)", "limit.cjs", "", ""},
		{"allowed require", "js", "domain.cjs", "const limit=require('limits');exports.ok=n=>n>limit.n", "app.cjs", "const domain=require('./domain.cjs');domain.ok(1)", "", "limits", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{tc.coreFile: {Data: []byte(tc.coreSrc)}, tc.shellFile: {Data: []byte(tc.shellSrc)}}
			cores := []string{tc.coreFile}
			if tc.extra != "" {
				cores = append(cores, tc.extra)
				fsys[tc.extra] = &fstest.MapFile{}
			}
			r, err := Run(fsys, tc.lang, cores, []string{tc.shellFile}, []string{tc.allow}, nil)
			if err != nil || (tc.want == "") != r.Passed() || !strings.Contains(strings.Join(r.Problems, "\n"), tc.want) {
				t.Fatalf("%+v, %v", r, err)
			}
		})
	}
}
