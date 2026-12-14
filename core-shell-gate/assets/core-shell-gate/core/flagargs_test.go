package core

import "testing"

func TestFlagArgumentRejection(t *testing.T) {
	const body = `package app
import ("flag"; "fmt")
type fakeFlags struct{}
func (fakeFlags) NArg() int {return 1}
func noArgs(fs *flag.FlagSet) error {
	if fs.NArg() > 0 { return fmt.Errorf("unexpected %q",fs.Arg(0)) }
	return nil
}
func choose(fs *flag.FlagSet) error {
	if fs.NArg() > 0 { return nil }
	return fmt.Errorf("required")
}
func other(fs fakeFlags) error {
	if fs.NArg() > 0 { return fmt.Errorf("denied") }
	return nil
}
`
	fset, pkgs := loaded(t, src{"example.com/m/app", map[string]string{"app.go": body}})
	seen := map[string]int{}
	for _, s := range ShellDecisions(fset, pkgs, Boundary{}) {
		seen[s.Decl]++
	}
	if seen["noArgs"] != 0 || seen["choose"] != 1 || seen["other"] != 1 {
		t.Fatal(seen)
	}
}
