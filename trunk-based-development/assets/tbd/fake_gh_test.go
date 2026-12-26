package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeGHs says what each fake gh does. The test program itself plays them: it starts under the name gh. A program that the
// tests build is new to the virus scanner of Windows in each run, and the scanner took such a small one for a virus.
var fakeGHs = map[string]func(ghCall){}

// fakeGH is the name of a fake in fakeGHs.
type fakeGH string

func newFakeGH(name string, play func(ghCall)) fakeGH {
	fakeGHs[name] = play
	return fakeGH(name)
}

func ghFileName() string {
	if runtime.GOOS == "windows" {
		return "gh.exe"
	}
	return "gh"
}

// install puts the fake into a directory of its own. What it reads and writes stands there too.
func (gh fakeGH) install(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gh.installIn(t, dir)
	return dir
}

func (gh fakeGH) installIn(t *testing.T, dir string) {
	t.Helper()
	// Linux refuses to start a program while another process still has it open for writing, so this is a link and not a copy.
	link := os.Link
	if runtime.GOOS == "darwin" {
		// Each new hard link has macOS look for malware in the program again, which wrongly refuses a few of 10,000 starts.
		link = os.Symlink
	}
	if err := link(sharedFakeGH(sharedDir), filepath.Join(dir, ghFileName())); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "fake"), string(gh), 0o600)
}

// ghCall is one start of a fake gh in dir.
type ghCall struct {
	dir  string
	args []string
}

// playFakeGH does nothing when the test program has its own name.
func playFakeGH() {
	exe, err := os.Executable()
	c := ghCall{dir: filepath.Dir(exe), args: os.Args[1:]}
	if err != nil {
		c.fail(err.Error())
	}
	if !strings.EqualFold(filepath.Base(exe), ghFileName()) {
		return
	}
	play, known := fakeGHs[c.read("fake")]
	if !known {
		c.fail("the tests know no fake gh for " + c.dir)
	}
	play(c)
	os.Exit(0)
}

// sharedFakeGH has a directory of its own: <sharedDir>/gh is where the real gh looks for its settings.
func sharedFakeGH(dir string) string { return filepath.Join(dir, "fake", ghFileName()) }

// copyForFakeGHs copies the test program. Windows does not delete a link to a program that runs, and this one runs to the end.
func copyForFakeGHs(dir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Dir(sharedFakeGH(dir)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(sharedFakeGH(dir), program, 0o700)
}

func (c ghCall) file(name string) string { return filepath.Join(c.dir, name) }

func (c ghCall) has(name string) bool {
	_, err := os.Stat(c.file(name))
	return err == nil
}

// read returns nothing when the file is not there.
func (c ghCall) read(name string) string {
	data, _ := os.ReadFile(c.file(name))
	return string(data)
}

func (c ghCall) add(name, text string) {
	f, err := os.OpenFile(c.file(name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		c.fail(err.Error())
	}
	_, _ = f.WriteString(text)
	_ = f.Close()
}

func (c ghCall) fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

// endpoint is the path of the call, or its last argument when no argument is a path of a repository.
func (c ghCall) endpoint() string {
	for _, a := range c.args {
		if strings.HasPrefix(a, "repos/") {
			return a
		}
	}
	return c.args[len(c.args)-1]
}
