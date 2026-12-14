package sourcegate

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

const (
	callbackDomain = "exports.decide=n=>n>0"
	callbackHead   = `const disk=require("node:fs"); const domain=require("./domain");` + "\n"
	callbackBody   = `disk.readFileSync("a"); domain.decide(1); disk.readFileSync("b"); domain.decide(2);`
)

// runCallbacks runs the gate over domain.<ext> as the core and app.<ext> as
// the shell, with the decision list.
func runCallbacks(t *testing.T, lang, ext, domain, shell string, list []core.Listed) core.Result {
	t.Helper()
	files := fstest.MapFS{"domain." + ext: {Data: []byte(domain)}, "app." + ext: {Data: []byte(shell)}}
	got, err := Run(files, lang, []string{"domain." + ext}, []string{"app." + ext}, nil, list)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSourceWalksAModuleLevelCallbackUnderTheNameOfItsPlace(t *testing.T) {
	for _, tc := range []struct{ name, lang, ext, domain, shell, decl, expr string }{
		{"route callback", "js", "js", callbackDomain, callbackHead + `app.post("/orders", async (req, res) => { ` + callbackBody + ` });`, "post /orders", "domain.decide(2)"},
		{"route with middleware", "js", "js", callbackDomain, callbackHead + `app.get('/items', auth, function (req, res) { ` + callbackBody + ` });`, "get /items", "domain.decide(2)"},
		{"template path", "js", "js", callbackDomain, callbackHead + "router.put(`/items`, (req, res) => { " + callbackBody + " });", "put /items", "domain.decide(2)"},
		{"template path with a value", "js", "js", callbackDomain, callbackHead + "router.put(`/${base}`, (req, res) => { " + callbackBody + " });", "put", "domain.decide(2)"},
		{"no path", "js", "js", callbackDomain, callbackHead + `app.use((req, res, next) => { ` + callbackBody + ` });`, "use", "domain.decide(2)"},
		{"plain callee", "js", "js", callbackDomain, callbackHead + `setTimeout(() => { ` + callbackBody + ` }, 10);`, "setTimeout", "domain.decide(2)"},
		{"module.exports", "js", "js", callbackDomain, callbackHead + `module.exports = async () => { ` + callbackBody + ` };`, "module.exports", "domain.decide(2)"},
		{"assignment", "js", "js", callbackDomain, callbackHead + `let f; f = () => { ` + callbackBody + ` };`, "f", "domain.decide(2)"},
		{"function expression", "js", "js", callbackDomain, callbackHead + `const h = function () { ` + callbackBody + ` };`, "h", "domain.decide(2)"},
		{
			"export default", "ts", "ts", "export const decide=(n:number)=>n>0",
			`import {readFileSync as read} from "node:fs"; import {decide} from "./domain";` + "\n" +
				`export default async () => { read("a"); decide(1); read("b"); decide(2); };`, "default", "decide(2)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// given IO, core, IO, core in the body of a function with no name at module level
			// when the gate runs
			got := runCallbacks(t, tc.lang, tc.ext, tc.domain, tc.shell, nil)

			// then the body is walked under the name of where the function sits
			problems := strings.Join(got.Problems, "\n")
			want := core.NewKey("app."+tc.ext, tc.decl, tc.expr, core.KindPingpong).String()
			if !strings.Contains(problems, want) || strings.Count(problems, "\tpingpong ") != 1 {
				t.Errorf("want one pingpong site %q, got:\n%s", want, problems)
			}
		})
	}
}

func TestSourceCountsCallbacksThatShareAName(t *testing.T) {
	// given two route callbacks for the same path, each with the same shell branch
	shell := callbackHead + `const ok = () => domain.decide(1);
app.get("/", (req, res) => { if (req.query.q) { res.send(1); } });
app.get("/", (req, res) => { if (req.query.q) { res.send(2); } });`
	key := "app.js\tget /\treq.query.q\tbranch\tlisted by a test"
	once, err := core.ParseDecisions([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	twice, err := core.ParseDecisions([]byte(key + "\n" + key))
	if err != nil {
		t.Fatal(err)
	}

	// when the list names the decision once, then twice
	listedOnce := runCallbacks(t, "js", "js", callbackDomain, shell, once)
	listedTwice := runCallbacks(t, "js", "js", callbackDomain, shell, twice)

	// then the gate counts the two sites under one key
	if got := strings.Join(listedOnce.Problems, "\n"); !strings.Contains(got, "(listed 1, found 2)") {
		t.Errorf("listed once: want a count mismatch, got:\n%s", got)
	}
	if !listedTwice.Passed() {
		t.Errorf("listed twice: want a pass, got:\n%s", strings.Join(listedTwice.Problems, "\n"))
	}
}

func TestSourceKeepsTheKeysItCannotName(t *testing.T) {
	for _, tc := range []struct{ name, lang, ext, domain, shell, want, unwanted string }{
		{
			"a branch in a route callback moves off <module>", "js", "js", callbackDomain,
			callbackHead + `const ok = () => domain.decide(1); app.post("/orders", (req, res) => { if (req.body.x) { res.send(1); } });`,
			"app.js\tpost /orders\treq.body.x\tbranch", "<module>",
		},
		{
			"an immediately called function stays <module> and is not walked", "js", "js", callbackDomain,
			callbackHead + `const ok = () => domain.decide(1); (() => { if (flag) { go(); } ` + callbackBody + ` })();`,
			"app.js\t<module>\tflag\tbranch", "\tpingpong ",
		},
		{
			"a constructor's callback is not walked", "js", "js", callbackDomain,
			callbackHead + `new Router("/x", () => { ` + callbackBody + ` });`,
			"", "\tpingpong ",
		},
		{
			"a computed callee's callback is not walked", "js", "js", callbackDomain,
			callbackHead + `handlers[k]("/x", () => { ` + callbackBody + ` });`,
			"", "\tpingpong ",
		},
		{
			"a function expression inside a named function keeps the outer name", "js", "js", callbackDomain,
			callbackHead + `function outer() { const h = function () { ` + callbackBody + ` }; }`,
			"app.js\touter\tdomain.decide(2)\tpingpong", "\th\t",
		},
		{
			"a Python lambda is not walked", "python", "py", "def decide(n): return n > 0",
			"from domain import decide\nhandler = lambda: [open('a'), decide(1), open('b'), decide(2)]\n",
			"", "\tpingpong ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// when the gate runs
			got := strings.Join(runCallbacks(t, tc.lang, tc.ext, tc.domain, tc.shell, nil).Problems, "\n")

			// then the key is as pinned
			if !strings.Contains(got, tc.want) || strings.Contains(got, tc.unwanted) {
				t.Errorf("want %q and no %q, got:\n%s", tc.want, tc.unwanted, got)
			}
		})
	}
}

func TestSourceStillFindsModuleStateInACoreCallback(t *testing.T) {
	// given a core file whose exported function with no name keeps a let and a mutable literal
	domain := "module.exports = (n) => { let seen = []; return n > 0; };"
	shell := `const decide = require("./domain"); function run(n) { return decide(n); }`

	// when the gate runs
	got := runCallbacks(t, "js", "js", domain, shell, nil)

	// then the core is still not pure
	if problems := strings.Join(got.Problems, "\n"); got.CoreViolations == 0 || !strings.Contains(problems, "module state") {
		t.Errorf("want a module state violation, got %d:\n%s", got.CoreViolations, problems)
	}
}
