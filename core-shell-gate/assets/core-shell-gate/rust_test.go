package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/fake"
)

func TestRustBoundary(t *testing.T) {
	const domain = "pub fn decide(n:i32)->bool { n > 0 }"
	for _, tc := range []struct {
		name, core, shell string
		code              int
		want              string
	}{
		{"dispatch", domain, "use crate::domain::decide as classify; fn run(n:i32)->i32 {match classify(n) {true=>1,false=>0}}", 0, "problems 0"},
		{"local", domain, "fn run(n:i32)->bool {let yes=crate::domain::decide(n); if yes {true} else {false}}", 0, "problems 0"},
		{"branch", domain, "fn run(n:i32)->bool {crate::domain::decide(n) && n > 10}", 1, "n > 10"},
		{"shell match", domain, "fn run(n:i32)->bool {match n {0=>false,_=>crate::domain::decide(n)}}", 1, "run\tn\tswitch"},
		{"range on core value", "pub fn price(n:i32)->i32 {if n>0 {n} else {0}}", "fn run(n:i32)->bool {match crate::domain::price(n) {100.. =>true,_=>false}}", 1, "100.."},
		{"bare guard", domain, "fn run(n:i32, override_it:bool)->bool {match crate::domain::decide(n) {true if override_it=>true,_=>false}}", 1, "override_it"},
		{"absolute io", "pub fn decide(n:i32)->bool {let _=::std::fs::read(\"x\"); n>0}", "fn run()->bool {crate::domain::decide(1)}", 1, "core symbol"},
		{"grouped enum alias", "pub enum Decision{Pay,Stop} pub fn decide(n:i32)->Decision{if n>0 {Decision::Pay} else {Decision::Stop}}", "use crate::domain::{Decision,decide as class}; fn run(n:i32)->bool {match class(n){Decision::Pay=>true,Decision::Stop=>false}}", 0, "problems 0"},
		{"guard", domain, "fn run(n:i32)->bool {match crate::domain::decide(n) {true if n > 10=>true,_=>false}}", 1, "n > 10"},
		{"clock", "use std::time::SystemTime as Clock; pub fn decide(n:i32)->bool {let _=Clock::now(); n>0}", "fn run()->bool {crate::domain::decide(1)}", 1, "core symbol"},
		{"tests", domain + "\n#[cfg(test)] mod tests {fn log(){println!(\"test\");}}", "fn run()->bool{crate::domain::decide(1)}", 0, "problems 0"},
		{"shadowed", domain, "use crate::domain::decide; fn run(decide:fn(i32)->bool)->bool {decide(1)}", 1, "no shell package calls"},
		{"wrong module", domain, "use crate::other::decide; fn run()->bool {decide(1)}", 1, "no shell package calls"},
		{"malformed", domain, "fn run( {", 2, "invalid syntax"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, src := range map[string]string{"domain.rs": tc.core, "app.rs": tc.shell} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"-lang", "rust", "-module", dir, "-core", "domain.rs", "-shell", "app.rs", "-decisions", "list"}
			code, out, diag := runGate(t, args, nil, fake.DecisionLists{"list": ""})
			if code != tc.code || !strings.Contains(out+diag, tc.want) {
				t.Fatalf("exit %d, %s%s", code, out, diag)
			}
		})
	}
}
