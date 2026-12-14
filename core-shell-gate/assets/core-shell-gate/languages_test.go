package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/fake"
)

func TestSourceLanguageGate(t *testing.T) {
	for _, tc := range []struct{ lang, ext, pure, thin string }{
		{"ts", "ts", "export function ok(n: number) { return n > 0 }", "import {ok} from './core'; export function run(n: number) { return ok(n) }"},
		{"js", "js", "export function ok(n) { return n > 0 }", "import {ok} from './core.js'; export function run(n) { return ok(n) }"},
		{"python", "py", "def ok(n):\n    return n > 0\n", "from core import ok\ndef run(n):\n    return ok(n)\n"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			dir := t.TempDir()
			for file, src := range map[string]string{"core." + tc.ext: tc.pure, "app." + tc.ext: tc.thin} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"-lang", tc.lang, "-module", dir, "-core", "core." + tc.ext, "-shell", "app." + tc.ext, "-decisions", "list"}
			code, out, diag := runGate(t, args, nil, fake.DecisionLists{"list": ""})
			if code != exitOK {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, diag)
			}
		})
	}
}
