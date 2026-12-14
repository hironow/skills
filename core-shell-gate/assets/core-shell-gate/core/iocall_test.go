package core

import (
	"slices"
	"testing"
)

// pingpongAround loads a shell function that reads a file, calls the core,
// runs between, and calls the core again, and reports whether the second core
// call closes a pingpong. importPath, when set, and decls go into the shell
// file; deps are more packages it may import; allow are the -allow-import
// paths.
func pingpongAround(t *testing.T, importPath, decls, between string, allow []string, deps ...src) bool {
	t.Helper()
	imports := ""
	if importPath != "" {
		imports = "\t" + importPath + "\n"
	}
	shell := "package app\n\nimport (\n\t\"os\"\n\n\t\"example.com/m/core\"\n" + imports + ")\n\n" + decls +
		"\nfunc run() {\n\tos.ReadFile(\"a\")\n\tcore.Plan(1)\n\t" + between + "\n\tcore.Decide(2)\n}\n"
	srcs := append([]src{{corePath, map[string]string{"core/core.go": coreFixture}}}, deps...)
	srcs = append(srcs, src{"example.com/m/app", map[string]string{"app/app.go": shell}})
	fset, pkgs := loaded(t, srcs...)
	b := coreBoundary()
	b.AllowImports = allow
	return len(pingpongKeys(ShellDecisions(fset, pkgs[len(pkgs)-1:], b))) > 0
}

func TestPingpongCountsEveryCallTheCoreMayNotMakeAsIO(t *testing.T) {
	for _, c := range []struct{ name, importPath, decls, between string }{
		{"a port", "", "type saver interface{ Save(string) error }\n\nvar s saver\n", `_ = s.Save("x")`},
		{"a database/sql call", `"database/sql"`, "var db *sql.DB\n", `db.Query("select 1")`},
		{"http.Get", `"net/http"`, "", `http.Get("http://x")`},
		{"an http.Client", `"net/http"`, "var c *http.Client\n", `c.Do(nil)`},
		{"log.Printf", `"log"`, "", `log.Printf("x")`},
		{"time.Now", `"time"`, "", `_ = time.Now()`},
		{"a timer's Stop", `"time"`, "var tm *time.Timer\n", `tm.Stop()`},
		{"fmt.Println", `"fmt"`, "", `fmt.Println("x")`},
		{"atomic.AddInt64", `"sync/atomic"`, "var n int64\n", `atomic.AddInt64(&n, 1)`},
		{"io.ReadAll", `"io"`, "var r io.Reader\n", `io.ReadAll(r)`},
		{"a bufio.Scanner", `"bufio"`, "var sc *bufio.Scanner\n", `sc.Scan()`},
		{"an os.File method", "", "var f *os.File\n", `f.Close()`},
		{"filepath.Abs", `"path/filepath"`, "", `filepath.Abs("x")`},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given the call between two core calls, after a read, when the
			// shell is checked, then the second core call closes a pingpong
			if !pingpongAround(t, c.importPath, c.decls, c.between, nil) {
				t.Error("no pingpong")
			}
		})
	}
}

func TestPingpongLeavesOutCallsThatDoNoIO(t *testing.T) {
	for _, c := range []struct{ name, importPath, decls, between string }{
		{"os.IsNotExist", "", "", `os.IsNotExist(nil)`},
		{"os.IsExist", "", "", `os.IsExist(nil)`},
		{"os.IsPermission", "", "", `os.IsPermission(nil)`},
		{"os.IsTimeout", "", "", `os.IsTimeout(nil)`},
		{"os.IsPathSeparator", "", "", `os.IsPathSeparator('/')`},
		{"os.SameFile", "", "", `os.SameFile(nil, nil)`},
		{"net.JoinHostPort", `"net"`, "", `net.JoinHostPort("h", "1")`},
		{"net.SplitHostPort", `"net"`, "", `net.SplitHostPort("h:1")`},
		{"net.ParseIP", `"net"`, "", `net.ParseIP("10.0.0.1")`},
		{"net.ParseCIDR", `"net"`, "", `net.ParseCIDR("10.0.0.0/8")`},
		{"a net.IP method", `"net"`, "var ip net.IP\n", `_ = ip.String()`},
		{"a net.IPMask method", `"net"`, "var m net.IPMask\n", `m.Size()`},
		{"a net.IPNet method", `"net"`, "var n *net.IPNet\n", `n.Contains(nil)`},
		{"http.StatusText", `"net/http"`, "", `http.StatusText(200)`},
		{"http.CanonicalHeaderKey", `"net/http"`, "", `http.CanonicalHeaderKey("a")`},
		{"http.NewRequest", `"net/http"`, "", `http.NewRequest("GET", "u", nil)`},
		{"http.NewRequestWithContext", `"net/http"`, "", `http.NewRequestWithContext(nil, "GET", "u", nil)`},
		{"http.Header.Get", `"net/http"`, "var h http.Header\n", `h.Get("a")`},
		{"http.Header.Set", `"net/http"`, "var h http.Header\n", `h.Set("a", "b")`},
		{"http.Header.Add", `"net/http"`, "var h http.Header\n", `h.Add("a", "b")`},
		{"http.Header.Del", `"net/http"`, "var h http.Header\n", `h.Del("a")`},
		{"http.Header.Values", `"net/http"`, "var h http.Header\n", `h.Values("a")`},
		{"http.Header.Clone", `"net/http"`, "var h http.Header\n", `h.Clone()`},
		{"fs.ValidPath", `"io/fs"`, "", `fs.ValidPath("a")`},
		{"error's Error", "", "var err error\n", `_ = err.Error()`},
		{"a fmt.Stringer", `"fmt"`, "var s fmt.Stringer\n", `_ = s.String()`},
		{"fmt.Sprint", `"fmt"`, "", `_ = fmt.Sprint(1)`},
		{"strings.TrimSpace", `"strings"`, "", `strings.TrimSpace("x")`},
		{"filepath.Join", `"path/filepath"`, "", `filepath.Join("a", "b")`},
		{"a time.Time method", `"time"`, "var at time.Time\n", `at.Add(time.Second)`},
		{"a builtin and a conversion", "", "", `_ = len(string(rune(1)))`},
		{"a shell function with no I/O", "", "func helper() int { return 1 }\n", `helper()`},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given the call between two core calls, after a read, when the
			// shell is checked, then the second core call closes no pingpong
			if pingpongAround(t, c.importPath, c.decls, c.between, nil) {
				t.Error("pingpong")
			}
		})
	}
}

func TestPingpongCountsAShellFunctionWhoseBodyDoesIO(t *testing.T) {
	for _, c := range []struct {
		name, decls, between string
		want                 bool
	}{
		{"a function that reads", "func load() { os.ReadFile(\"x\") }\n", `load()`, true},
		{"a function declared before the one it calls", "func outer() { inner() }\n\nfunc inner() { os.ReadFile(\"x\") }\n", `outer()`, true},
		{"mutual recursion, one side reads", "func ping(n int) { pong(n) }\n\nfunc pong(n int) { os.ReadFile(\"x\"); ping(n) }\n", `ping(1)`, true},
		{"mutual recursion, neither reads", "func even(n int) bool { return n == 0 || odd(n-1) }\n\nfunc odd(n int) bool { return n != 0 && even(n-1) }\n", `even(2)`, false},
		{"a function literal that reads", "func later() func() { return func() { os.ReadFile(\"x\") } }\n", `later()`, true},
		{"a generic method that reads", "type box[T any] struct{ v T }\n\nfunc (b *box[T]) save() { os.ReadFile(\"x\") }\n", `(&box[int]{}).save()`, true},
		{"a generic method that does not", "type box[T any] struct{ v T }\n\nfunc (b *box[T]) get() T { return b.v }\n", `(&box[int]{}).get()`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a call of a shell function between two core calls, after
			// a read, when the shell is checked, then the second core call
			// closes a pingpong exactly when the function's body does I/O
			if got := pingpongAround(t, "", c.decls, c.between, nil); got != c.want {
				t.Errorf("pingpong = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPingpongCountsAFunctionOfAnotherShellPackageWhoseBodyDoesIO(t *testing.T) {
	for _, c := range []struct {
		name, between string
		want          bool
	}{
		{"one that reads", `store.Load()`, true},
		{"one that does not", `store.Pure()`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given two shell packages, one calling the other between two
			// core calls, after a read
			fset, pkgs := loaded(t,
				src{corePath, map[string]string{"core/core.go": coreFixture}},
				src{"example.com/m/store", map[string]string{"store/store.go": "package store\n\nimport \"os\"\n\nfunc Load() { os.ReadFile(\"x\") }\n\nfunc Pure() int { return 1 }\n"}},
				src{"example.com/m/app", map[string]string{"app/app.go": "package app\n\nimport (\n\t\"os\"\n\n\t\"example.com/m/core\"\n\t\"example.com/m/store\"\n)\n\nfunc run() {\n\tos.ReadFile(\"a\")\n\tcore.Plan(1)\n\t" + c.between + "\n\tcore.Decide(2)\n}\n"}},
			)

			// when both are checked as shell
			got := len(pingpongKeys(ShellDecisions(fset, pkgs[1:], coreBoundary()))) > 0

			// then the call is I/O exactly when its body does I/O
			if got != c.want {
				t.Errorf("pingpong = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPingpongCountsAFuncParameterEveryCallerBindsToIO(t *testing.T) {
	const body = `
type saver interface{ Save() error }

var s saver

func load() { os.ReadFile("x") }
func pure() {}
func each(step func()) { os.ReadFile("a"); core.Plan(1); step(); core.Decide(2) }
func run() { each(load) }
func mixed(step func()) { os.ReadFile("a"); core.Plan(1); step(); core.Decide(2) }
func runMixed() { mixed(load); mixed(pure) }
func port(step func() error) { os.ReadFile("a"); core.Plan(1); step(); core.Decide(2) }
func runPort() { port(s.Save) }
`
	// when the shell is checked
	got := pingpongKeys(shellSites(t, body))

	// then a parameter is I/O when every caller passes a shell function that
	// does I/O or a port's method
	want := []Key{
		NewKey("app/app.go", "each", "core.Decide(2)", KindPingpong),
		NewKey("app/app.go", "port", "core.Decide(2)", KindPingpong),
	}
	if !slices.Equal(got, want) {
		t.Errorf("pingpong sites = %v, want %v", got, want)
	}
}

func TestPingpongCountsAShellFunctionThatDoesIOOnlyThroughAParameter(t *testing.T) {
	// given shell functions that do I/O only through injected parameters, so
	// no body reads by itself
	const body = `
type reader func(string) ([]byte, error)

func scan(read reader) { read("x") }
func start() { scan(os.ReadFile) }
func both(read reader) { read("a"); core.Plan(1); start(); core.Decide(2) }
func main2() { both(os.ReadFile) }
`
	// when the shell is checked
	got := pingpongKeys(shellSites(t, body))

	// then start is I/O, since scan reads through the parameter start binds
	want := []Key{NewKey("app/app.go", "both", "core.Decide(2)", KindPingpong)}
	if !slices.Equal(got, want) {
		t.Errorf("pingpong sites = %v, want %v", got, want)
	}
}

func TestPingpongCountsAForeignPackageUnlessItIsAllowed(t *testing.T) {
	sdk := src{"github.com/acme/sdk", map[string]string{"sdk.go": "package sdk\n\nfunc Fetch() int { return 1 }\n"}}
	store := src{"example.com/m/store", map[string]string{"store/store.go": "package store\n\nfunc Load() int { return 1 }\n"}}
	for _, c := range []struct {
		name, importPath, between string
		allow                     []string
		dep                       src
		want                      bool
	}{
		{"a third-party package", `"github.com/acme/sdk"`, `sdk.Fetch()`, nil, sdk, true},
		{"a module package that is not shell", `"example.com/m/store"`, `store.Load()`, nil, store, true},
		{"an -allow-import package", `"example.com/m/store"`, `store.Load()`, []string{"example.com/m/store"}, store, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// given a call of a package that is neither core nor shell nor
			// standard between two core calls, after a read, when the shell
			// is checked, then it is I/O unless -allow-import names it
			if got := pingpongAround(t, c.importPath, "", c.between, c.allow, c.dep); got != c.want {
				t.Errorf("pingpong = %v, want %v", got, c.want)
			}
		})
	}
}
