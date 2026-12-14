# The tool's contract

The CLI defaults to Go and accepts `-lang ts`, `-lang js`, `-lang python`, or `-lang rust`.
All modes build with `CGO_ENABLED=0` and use the same list, summary and exit codes.

What is promised is the command line, the list format, the output and the
exit codes. The Go packages inside the tool are not: they change without
notice. To build on the gate, run the binary; do not import its packages.

## TypeScript, JavaScript and Python

Both `ts` and `js` read mixed JS/TS directories, including JSX, TSX, and ESM
and CommonJS extensions. Python reads `.py`. Each repeated role names a
module-relative file or a recursive directory. Declaration files, test files
(`*.test.*`, `*.spec.*`, `test_*.py`, `*_test.py`, `conftest.py`), hidden
directories, test directories, dependencies, virtual environments, coverage
and build outputs are excluded during directory discovery. An empty selection,
overlapping roles, unreadable source or incomplete syntax gives exit 2.

The single binary embeds pinned GoTreeSitter grammars because Go's standard
library parses Go source only. The gate reads syntax without executing source.
A core must contain a conditional, comparison, logical expression or dispatch.
A shell must call an imported core binding. The checker recognizes relative
ES imports, top-level literal CommonJS variable imports, and Python module,
relative and from-imports rooted at `-module`. Import aliases are supported.
A direct conditional on a recognized core call is exempt. A bare condition on
a variable assigned that call in the immediately preceding statement is also exempt. Other conditions,
comparisons, logical expressions, switch/match subjects and nested decisions
produce list keys with the source expression and containing declaration.

Core imports must resolve to selected core files, a small Python value-module
list (`math`, `typing`, `__future__`, `enum`, `dataclasses`, `decimal`,
`fractions`, `operator`) or an explicit `-allow-import` specifier. Rules also
flag recognizable clock, randomness, I/O and scheduling calls, await
expressions, module-level mutable declarations and literals, Python
global/nonlocal statements and explicit function types.

These are syntactic rules. Type resolution, indirect or aliased effects,
untyped callbacks, computed imports, re-exports, dependency-injection
containers and path aliases are outside their scope. A branch on a local
holding an earlier core result can need a list entry. An allowlisted import
is a trust decision. Keep the project's normal type and build checks.

## Rust

Use one invocation per crate. Select individual `.rs` files or recursive
directories relative to `-module`. File-backed modules use the conventional
`src/domain.rs` or `src/domain/mod.rs` layout. The CLI also accepts the source
root itself as `-module`. Discovery skips `target/` and test directories.
The analysis skips items marked `#[test]` or `#[cfg(test)]`.

The shell check follows direct `crate::`, `self::` and `super::` paths and
explicit `use` bindings, including groups and aliases. A direct core call
or its result in the immediately preceding simple `let` can drive an
`if` or `match`. Enum variant dispatch is allowed. Literal and range
patterns, arm guards, comparisons and logical operators can introduce shell
decisions even when the matched value comes from the core.

Core checks cover `use` imports, recognized filesystem, clock, network,
randomness and scheduling calls, known I/O macros such as `println!`,
statics, `.await` and explicit function types. Use `-allow-import` with a
reviewed Rust path to allow that import and its descendants. The symbol
check still applies to recognized calls.

This mode reads source without invoking Cargo or rustc. It does not expand
macros, evaluate feature flags, resolve trait methods, glob imports or
re-exports, or reconstruct inline modules, custom crate roots and
cross-crate paths. Source parsing and boundary checks complement `cargo check`.

## Go packages


The following Go rules apply to whole packages named with `-core` and `-shell`.

## Core / shell architecture

- **Functional core (`core/`)**: values in, values out, with no I/O. It takes
  parsed, type-checked packages (`*ast.File`, `*types.Info`) and the decision
  list's text. It holds the purity rules (`PurityViolations`), the shell's
  decision sites (`ShellDecisions`), the two emptiness checks
  (`CoreDecisionCount`, `ShellCallsCore`), the list (`ParseDecisions`,
  `Compare`), and the verdict (`Check`). The tool runs its own gate:
  `-core ./core -shell .` with `-allow-import go/ast -allow-import go/token
  -allow-import go/types -allow-import go/printer`.
- **Imperative shell (`.`) and ports**:
  - `PackageLoader` loads the packages. `GoList` is the real adapter;
    `fake.Loader` loads in-memory sources.
  - `DecisionListReader` reads the list. `osFiles` is the real adapter;
    `fake.DecisionLists` is the fake.
  - `realMain` takes both ports and the output writers. Only `main()` reads
    the clock, to print the time taken.
  - One contract test suite runs against both loaders. The binary links no
    fake (`TestTheBinaryLinksNoFake`).

## Loading

- `realMain` cleans each pattern the way `go list` reports it in `Match`, so
  `./core/` and `./core` are the same pattern. Like the go command, it
  cleans an absolute pattern as a file path, and gives any other pattern
  forward slashes (`.\core` on Windows is `./core`).
- An argument after the flags is a tool error: every pattern comes with
  `-core` or `-shell`, so none is dropped unchecked.
- The gate tells packages apart by import path, never by `*types.Package`
  identity. A loader reads an imported package from export data, so the core
  package a shell imports is a different object from the one loaded for the
  core. The fake and the core's test helper hand out copies the same way, so
  a test fails if code compares the objects.
- The files judged are those of a build without cgo, so a file behind a
  `cgo` build constraint is judged the same everywhere. `GoList` runs
  `go list -e` three times in `-module`. The first two compile nothing, so a
  cgo package or a bad pattern is refused before anything builds:
  1. With `CGO_ENABLED=1`, looking only at `CgoFiles`. So a cgo file is
     refused even when cgo is off (a `GOOS` for another system, no C
     compiler) and go list would skip it. A package that fails to load only
     with cgo on (every file is `!cgo`) is not refused here.
  2. With `CGO_ENABLED=0`, for each package's `Error` and `Match`.
  3. With `-export -deps` and `CGO_ENABLED=0`, to get each dependency's
     export data.
- It parses each matched package's `GoFiles`, never `_test.go`, under its
  path relative to `-module`. It type-checks each package with `go/types`:
  - The importer reads the export data `go list` names, after applying that
    package's `ImportMap`.
  - `Sizes` come from `go env GOARCH`.
- It also returns, for every package the matched ones reach, whether it is
  standard, from `go list`'s `Standard` field. The pingpong rules read it.
- These are tool errors (exit 2):
  - a pattern given to both `-core` and `-shell`
  - a pattern that matches no package (judged by `go list`'s `Match`)
  - a package matched in both roles
  - a package with `CgoFiles`
  - a package or dependency that fails to load or build
  - a type error
- Build the tool with the same Go as `-go`. `go/importer` reads the export data
  of its own Go version.

## The core's purity rules

Each finding is a core violation. No list excuses it.

| rule | what fails |
| --- | --- |
| `import` | an import that is not in the pure standard library list below, not another core package, and not given with `-allow-import` |
| `symbol` | see the list below |
| `concurrency` | a `go` statement, a `select` statement, a channel type, a send, a receive, or a `range` over a channel |
| `package var` | a package-level `var`, except: names that are all `_` whose values hold no call (conversions do not count; builtins such as `len` do), and sentinel errors of type `error`, one value per name, whose value is `errors.New(...)` or `fmt.Errorf(...)` with no call among the arguments |
| `init` | a `func init()` |
| `input` | see the list below |

The pure standard library list:

```
bytes cmp container/heap container/list container/ring crypto/sha256
crypto/sha512 encoding/base32 encoding/base64 encoding/binary encoding/hex
errors fmt hash hash/adler32 hash/crc32 hash/crc64 hash/fnv iter maps math
math/big math/bits math/cmplx net/netip net/url path regexp regexp/syntax
slices sort strconv strings time unicode unicode/utf16 unicode/utf8 unique
```

The `symbol` rule applies even when the package is allowed. It names
package-level objects only: the method `deadline.After(now)` is fine, the
function `time.After(d)` is not. It fails on:

- `time`'s `Now`, `Since`, `Until`, `Sleep`, `After`, `AfterFunc`, `Tick`,
  `NewTimer`, `NewTicker`, `Local`, and `LoadLocation`.
- The `Local` method of `time.Time`, and the `Reset` and `Stop` methods of
  `time.Timer` and `time.Ticker`, as calls or method values.
- `fmt`'s `Print`, `Printf`, `Println`, `Fprint`, `Fprintf`, `Fprintln`,
  `Scan`, `Scanf`, `Scanln`, `Fscan`, `Fscanf`, and `Fscanln`.
- Every package-level name of `os`, `syscall`, `unsafe`, `sync`, and
  `sync/atomic`, constants and types included. Without `-allow-import`, the
  import fails the `import` rule as well.
- The package-level functions and variables of `math/rand` and
  `math/rand/v2` whose names do not start with `New`.
- The builtins `print` and `println`. A local function with the same name is
  fine.

The `input` rule fails when one of these places has a disallowed type:

- The parameters and receiver of a function or method with an exported name
  (the receiver's type need not be exported). For a variadic parameter, the
  element type counts.
- The constraint of such a function's or method's type parameter. The
  constraint fails when its methods are disallowed, or when a term of its
  type set (walked through unions, embeddings, and named constraints) is a
  func type.
- An exported field of any struct type in the core. A field whose type is a
  type parameter is judged by its constraint.
- The results of a function or method with an exported name: a func type
  found in a result may not take a disallowed interface (so
  `func Handle(o Order) func(Store) error` fails). Its func-typed
  parameters are fine, so `iter.Seq` passes.
- The type in a type assertion or a type `switch` case, anywhere in the core.

Each type is walked through pointers, slices, arrays, maps (key and value),
channels, and a named type's underlying type. The walk stops at a struct (its
unexported fields are not seen) and judges an interface as it finds it. So
`[]Pricer`, `map[string]func()`, `*Store`, and `type Steps []func()` all fail.

A disallowed type is a func type, or an interface that is not one of these:

- An interface with no methods.
- `error`.
- `fmt.Stringer`.
- A sealed interface: every method unexported and declared in a core package.

## The shell's decision sites

A value **derives from the core** when it is one of these:

- A call to a function or method of a core package.
- A selection, index, or dereference of a value that derives from the core.
- A local variable whose every assignment's right-hand side derives from the
  core. Assignments include the definition, every `=`, and the variables a
  `range` over a deriving value defines. So in
  `plan := core.Plan(x); for _, s := range plan.Steps { ... }`, `s` derives.
  The locals are solved together as a greatest fixed point.

Parameters and package variables never derive from the core. A write to a
field, element, or pointee of a local (`d.Retry = force`, `d.Items[i] = x`,
`*p = x`, `d.Kind++`) is an assignment to that local: `d` still derives only
when what is written derives. A local whose address is taken (`p := &d`,
`&d.Retry`) never derives, because the gate does not follow writes through a
pointer. The gate does not follow a write through another name for the same
memory: a copied pointer (`q := p; q.Retry = force`), a slice or map copied
out of the local (`s := d.Items; s[0].Retry = force`), or a pointer method
called on it (`d.Normalize()`). After such a write, `p` and `d` still derive.

A condition is **exempt** when, with parentheses and `!` stripped, it is one of
these:

- **E1**: `x == nil` or `x != nil`, where `x` has type `error`.
- **E2**: `==` or `!=` between a value that derives from the core and a
  package-level `const` or `var` that a core package declares.
- **E3**: a call to a function or method of a core package.
- **E4**: a value that derives from the core.
- **E5**: a local variable whose every assignment is the second value of a
  type assertion or a channel receive, or of a map index whose map derives
  from the core. A lookup in any other map (`_, ok := blocked[c]`) is a
  decision.
- **E6**: a call to `errors.Is`, `errors.As`, `os.IsNotExist`, `os.IsExist`,
  `os.IsPermission`, or `os.IsTimeout`.
- **E7**: `&&` or `||` where both sides are exempt.
- **E8**: a flags-only Go CLI rejects positional arguments with
  `if fs.NArg() > 0 { return fmt.Errorf(...) }`. The method must resolve to
  `(*flag.FlagSet).NArg`, the error return must be the only statement in the
  body, and the guard must have no `else`.

The sites:

- **`branch`**:
  - Each binary `== != < <= > >= && ||` whose expression is not exempt by
    E1, E2, E7, or E8.
  - Each call of the `Before` or `After` method of `time.Time`.
  - Each `if` condition, or case of a `switch` with no tag, that holds no
    other `branch` site and is not exempt. So `if a.Before(b)` is one site.
  - A `for` condition counts only its operators, and an operator inside a
    function literal belongs to that literal, not to the enclosing condition.
- **`switch`**: each `switch` with a tag. It is not a site when the tag derives
  from the core and every case value is a `const` or `var` that a core package
  declares.
- **`sql`**: count one site for a static shell query that uses `NOW()`,
  `CURRENT_TIMESTAMP`, `CASE WHEN`, or compares values in `WHERE` with
  `=`, `!=`, `<>`, `<`, `<=`, `>`, or `>=`. A query starts with SELECT,
  WITH, INSERT, UPDATE, DELETE, MERGE, or REPLACE. Keywords ignore case;
  comments, quoted values, quoted identifiers and dollar-quoted bodies are
  skipped. A simple parameterized primary-key lookup also counts.
  The key is the original literal expression. Go also checks folded constant
  additions as one expression. The source modes check individual static text
  literals, including multiline forms. Interpolation, runtime assembly, and
  dialect-specific escape syntax are outside the check.
- **`pingpong` (TS/JS, Python and Rust)**: an I/O call, a core call,
  another I/O call and another core call on one path form a site at the
  last call. Each later I/O call followed by a core call forms another
  site. A call is I/O when it calls:
  - a name imported or required from a module that core may not import:
    not a core file, not named by `-allow-import`, and in Python not a pure
    standard module such as `math` or `typing`. A pure function of such a
    module counts too; name the module in `-allow-import` to stop that.
  - a name core may not call: `print`, `open`, `input`, `fetch`, `Date`,
    `Date.now`, `Math.random`, `setTimeout` and the like, and anything
    under `console.`, `process.`, `os.`, `sys.`, `time.` and the like. A
    local name that shadows one is not I/O. Other members of the names in
    the first list, such as `Date.parse`, are not I/O either.
  - a method or a function reached through a field of `this` or `self`,
    unless the class defines a method of that name. A function that a class
    field holds (`handle = () => ...`) is a field, not a method.
  - a function of the file, or a method of the class or impl block through
    `this` or `self`, when some path through its body is I/O, through other
    functions of the file too. A function of the file is one defined at the
    top level, exported or not, including `const f = () => ...`. A
    parameter or a local name that shadows it is not that function.
  - in Rust, a path into `std::fs`, `std::io`, `std::net`, `std::env`,
    `std::process`, `std::thread`, `std::sync`, `rand` or `tokio`,
    `SystemTime::now` and `Instant::now`, a path through a name bound by a
    `use` that core may not make, and a macro such as `println!`, `dbg!`,
    `env!` or `include_str!`.
  An `await` (`.await` in Rust) is I/O too, unless it waits on a core call,
  on `Promise.resolve` or `Promise.reject`, or on a call of a function of
  the file. The Go rules for injected
  parameters and planned loops are specific to Go. The scan follows every
  path through a function body with the states the Go scan keeps, so a then
  branch and an else branch never combine. Each site is reported once.
  - `if`: the conditions of `if`, `else if` and `elif` run in order, and
    each body starts after its own. Without `else`, the paths that fail
    every condition skip the statement.
  - Loops: a collection (`for ... of`, `for ... in`, Python and Rust `for`)
    is evaluated once. A condition runs before each iteration and once more
    when the loop ends by it. The body is walked until its start stops
    changing, so a sequence that spans two iterations is found. A `do` body
    runs at least once. A loop with no condition or with the constant
    `true` / `True`, and Rust's `loop`, end only by `break`. Python's `else`
    clause on a loop runs when the loop ends without `break`.
  - `switch` (TS/JS): the case values run in order. A case starts after its
    own value, a body without `break` falls into the next case, and
    `default` starts after every value. Without `default`, the switch can be
    skipped.
  - `match`: a case starts after the guards before it and its own guard. A
    Python `match` can be skipped unless a case without a guard is `_` or a
    bare capture name. A Rust `match` cannot be skipped.
  - `try`: a handler (`catch`, `except`) starts from any point of the body,
    since any call may throw, and Python's `else` clause after the body. A
    Python `except` names what it catches, so the body's exceptions also
    reach an enclosing `try`. `finally` runs on the normal paths and on
    those that leave by an exception, `return`, `break` or `continue`; only
    the normal paths go on after it.
  - `return`, `throw`, `raise`, `break`, `continue`, and Rust's `panic!`,
    `unreachable!`, `todo!` and `unimplemented!` end a path, and a label
    (TS/JS and Rust) selects the loop or statement a `break` or `continue`
    reaches. A Rust `let ... else` block never completes.
  Receivers and arguments precede the call. The right operands of `&&`,
  `||`, `??`, `and` and `or`, and the arms of `?:` and of Python's
  conditional expression, are conditional. A nested function, lambda or
  closure is a separate function. A Rust block keeps its own `use` imports,
  and a `let` drops a name from them.
  Limits: a path that leaves by `break` or `continue` through `finally`
  reaches its target without the `finally` block. A labeled Rust block is
  not a `break` target, so such a `break` ends its path. A method call on a
  parameter or a local (`res.json()`, `client.get()`) is not I/O unless it
  is awaited, and neither is a call of a function the shell gets at run
  time, of a nested function, or of a method by its class name
  (`Repo.load()`, `Self::load()`). A function outside every named one is
  walked when it has a name: a declaration, a method, or an arrow function
  declared with `const`, `let` or `var`. A TS/JS callback with no name,
  such as `app.post("/o", async (req, res) => ...)`, `f = () => ...`,
  `module.exports = async () => ...` or `const h = function () {...}`,
  takes the name of where it sits (see "Keys of TS/JS callbacks with no
  name"). A Python lambda and a Rust closure outside every named function
  are not walked.
- **`pingpong` (Go)**: an I/O call, a core call, another I/O call and
  another core call on one path form a site at the last call. Each later
  I/O call followed by a core call forms another site. The key uses the core
  call expression. A call is I/O when the core could not make it. The first
  of these rules that fits decides:
  - a function or method of a core package is a core call, not I/O.
  - a pure function or method of a standard I/O package is not I/O:
    `os.IsNotExist`, `os.IsExist`, `os.IsPermission`, `os.IsTimeout`,
    `os.IsPathSeparator`, `os.SameFile`, `net.JoinHostPort`,
    `net.SplitHostPort`, `net.ParseIP`, `net.ParseCIDR`, every method of
    `net.IP`, `net.IPMask` and `net.IPNet`, `http.StatusText`,
    `http.CanonicalHeaderKey`, `http.NewRequest`,
    `http.NewRequestWithContext`, the `Get`, `Set`, `Add`, `Del`, `Values`
    and `Clone` methods of `http.Header`, and `fs.ValidPath`.
  - a method of an interface, a type parameter's included, is I/O unless
    the core may receive the interface (no methods, `error`, `fmt.Stringer`,
    or only unexported methods of a core package). A port is I/O.
  - a name the `symbol` rule keeps out of the core is I/O: `time.Now`,
    `fmt.Print*`, everything in `os` and `syscall`, and the rest of that
    rule.
  - a function or method of `os`, `os/exec`, `os/signal`, `os/user`, `net`,
    `net/http`, `net/rpc`, `net/smtp`, `database/sql`, `io`, `io/fs`,
    `io/ioutil`, `bufio`, `log`, `log/slog`, `log/syslog`, `crypto/rand`,
    `syscall` or `plugin` is I/O, and so are `filepath.Abs`,
    `filepath.EvalSymlinks`, `filepath.Glob`, `filepath.Walk` and
    `filepath.WalkDir`.
  - a function of any other standard package (as the `Standard` field of
    `go list` says, not guessed from the import path) or of a package named
    by `-allow-import` is not I/O.
  - a function or method of a shell package is I/O when a call in its body,
    or in a function literal in its body, is I/O. Calls of other shell
    functions count, across all the shell packages, until nothing more
    changes.
  - a function or method of any other package, such as a third-party module
    or a package of the module that is neither core nor shell, is I/O.
  A builtin, a conversion and a call of a func-typed variable or field are
  not I/O. A function parameter is I/O when every direct call to its
  ordinary non-variadic function in the same shell package passes, in that
  position, a function or method value that is I/O by these rules
  (`os.ReadFile`, a shell function that reads, a port's method
  `store.Save`). Reassignment or taking the parameter's address disables
  this inference. Method calls and indirect callers are outside this
  analysis.
  The scan follows every path through a function, except across a `goto`
  (see the limits below). At each point it keeps
  the set of states the paths reaching it can be in, so a then branch and
  an else branch never combine into a path that neither took. Each site is
  reported once.
  - `if`: the initializer and condition run on every path. Each body starts
    after them. After the `if` come the bodies that fall through, plus the
    skip path when there is no `else`. A constant condition keeps only its
    live edge.
  - `for`: the condition runs before each iteration and once more when the
    loop ends by it. `continue` returns to the post statement, and `break`
    leaves the loop. The body is walked until its start stops changing, so
    a sequence that spans two iterations is found. `for {}` and `for true {}`
    end only by `break`.
  - `range`: the expression runs once, and the iteration variables are
    assigned before each iteration. When the count is fixed (the length of
    an array, the value of an integer constant that fits in int64, or the
    runes of a string constant), a count of 0 never runs the body, 1 runs it
    once, and a larger count runs it at least once. Any other range can run
    zero or more times.
  - `switch` and type switch: the case expressions run in order. A clause
    can start after any of its own expressions, and `default` after all of
    them. `fallthrough` carries its paths to the next clause. Without
    `default`, the switch can be skipped. Without a tag, a constant case
    keeps only its live edge.
  - `select`: every channel and sent value is evaluated on entry. A
    receiving assignment runs only in its own case. There is no skip path.
  - `return`, `panic`, `break`, `continue` and `goto` end a path. A label
    adds a fresh path, since a `goto` may arrive there. `defer` and `go`
    evaluate the function value and the arguments at the statement.
  Receivers and arguments precede the call. A closure body is a separate
  function. The conditional right operands of `&&` and `||` are skipped.
  Limits: a `goto`, forward or backward, is not followed. Its path ends at
  the jump and its label starts a fresh one, so a sequence that crosses a
  `goto`, such as a loop built from one, is not seen. A switch with a
  constant tag does not compare it with constant
  cases. A nil channel in a `select` is a run-time value, so its case is
  not ruled out. A call is judged by the function it calls, not by what
  happens at run time: a call through a func-typed variable or field is not
  I/O; I/O behind an `io.Reader` or `io.Writer` handed to a pure package
  (`json.NewDecoder(r).Decode(&v)`) is not I/O; a call that only builds a
  value in an I/O package (`exec.Command`) is I/O; an interface with no
  side effects (`sort.Interface`, `hash.Hash`) and the methods of
  `context.Context` are I/O; a shell function is I/O when a function
  literal in its body does I/O, even if it never runs it; and a pure
  function of a module package left out of `-shell` (a parser in an adapter
  package) is I/O, so name every package of the module that is not core
  with `-shell`.
  List a required sequence with the reason for the interleaved I/O.
- **`nesting`**: each counted statement at level 2 or deeper within one
  function.
  - These raise the level of their bodies: an `if` / `else if` chain with at
    least one condition that is not exempt (all of its bodies), a `switch`
    that is a site, a `switch` with no tag with at least one case that is not
    exempt, and each `for` or `range`.
  - Counted statements: each `if` or `else if` whose own condition is not
    exempt, each such `switch`, and each `for` or `range`.
  - An `else if` stays at its parent's level.
  - A function literal starts again at level 0.
  - `select` statements and type switches are never counted.

The emptiness checks report one problem each:

- When the core packages together have no decision. A decision here is a
  binary operator of the set, a `Before` or `After` call, a bare condition, or
  a tagged `switch`, counted with no exemption.
- When no shell package calls a function or method of a core package.
  Conversions do not count as calls.

## Glossary anchor placement

Pass `-glossary-anchors FILE` in any language mode. Generate FILE from
`lake exe claims anchors` in the glossary, checking the command succeeded.
Each nonempty line has a term ID, a TAB, and `path#literal` or
`!path#literal`. Paths use forward slashes relative to the nearest enclosing
Git worktree root, or to `-module` in a standalone directory. The gate
preserves tabs and additional `#` characters inside the literal. It
validates row syntax before keeping only the rows inside `-module`.
Use the glossary’s own anchor check to cover the rest of the repository.

A positive row must match the exact literal in the selected file. In the shell
it contributes one `anchor` site per row, at the first matching line. The key
uses the module-relative file, glossary term ID, literal, and `anchor`.
Supply the boundary reason in the usual fifth field. A negative row checks
literal absence in either role and produces no placement. A malformed row or
failed literal assertion is a tool error (exit 2).

A positive row must sit in a selected file whenever the gate would read its
file if it were selected. Otherwise the gate stops with exit 2 and names
every such file, one line each in path order:
`anchor "<term>": <file> is in neither -core nor -shell; add it to one of them`.
The term is the file's first positive row.

- Go: a `.go` file that is not `_test.go`, with no name on its path that the
  go command ignores (`testdata`, `vendor`, or one starting with `_` or
  `.`), and outside a nested module (a `go.mod` in a directory between the
  file and `-module`).
  - The role comes from the directory. A file in the directory of a selected
    package that the loader did not read, because a build constraint left it
    out (`x_windows.go` when `GOOS` is linux), is read from `-module` and
    checked in that package's role, negative rows included.
  - Limit: a package with no source for the gate's `GOOS` cannot be selected
    (`go list` reports no file), so a positive anchor in it always stops the
    gate. Move the literal to a package the gate can load.
- Other modes: a file `collect` would pick when it walks the module root: an
  eligible source file with no directory on its path that the walk skips
  (`tests`, `__tests__`, `node_modules`, Rust's `target`, a hidden directory,
  and the rest of the list). A skipped directory counts at any depth, so
  `tests/common/mod.rs` needs no role.
- Negative rows and every other file (Lean, Quint, Markdown, JSON, a
  justfile) are checked only in selected files, and rows outside the module
  are dropped. The glossary's own anchor check covers them.

## The decision list

- One entry per line: `file<TAB>declaration<TAB>expression<TAB>kind<TAB>reason`.
  - `file` is relative to `-module`.
  - `declaration` is `Func`, `Recv.Method`, a var's names, or a type's name.
    An anchor uses the glossary term ID for this field. In the source
    modes, a site outside every function uses `<module>`, and a TS/JS
    callback with no name uses the name of where it sits (below).
  - `expression` is the condition as `go/printer` prints it, function literal
    bodies and composite literal elements included. For `nesting` it is
    `if <cond>`, `switch <tag>`, `switch`, `for <cond>`, `for`, or
    `range <x>`.
  - `kind` is `branch`, `switch`, `nesting`, `pingpong`, `sql`, or `anchor`.
- In every field, a backslash, TAB, LF, and CR are written as `\\`, `\t`,
  `\n`, and `\r`. So a key prints on one line, and two different expressions
  never share a key.
- Blank lines and lines that start with `#` are skipped.
- An entry with the wrong number of fields, an empty field, or an unknown kind
  is a tool error (exit 2). The reason is required.
- The decisions found and the list compare as multisets. Each disagreement is
  a problem:
  - `is a shell decision and is not listed`
  - `is listed but no such decision exists`
  - `appears a different number of times than it is listed (listed N, found N)`

### Keys of TS/JS callbacks with no name

In a TS/JS shell file, a function with no name of its own (an arrow
function, `function () {}` or `function* () {}`) outside every named
function takes its `declaration` from where it sits, and its paths are
walked like a named function's:

| where it sits | `declaration` |
| --- | --- |
| an argument of `x.m(...)` or `m(...)` | `m`, then a space and the first argument when that is a string or a template with no `${}`, without quotes: `app.post("/orders", ...)` is `post /orders`, `app.use(...)` is `use` |
| the right side of an assignment | the left side: `module.exports`, `exports.handler`, `f` |
| after `export default` | `default` |
| the value of a variable | the variable: `const h = function () {}` is `h` |

- Two callbacks with the same name, such as two `app.get("/")` in one file,
  share keys. List a decision once for each site; the list counts them.
  No line number or ordinal is added, so a key does not move when code
  around it does.
- A callback anywhere else (an object property, `new X(...)`, an
  immediately called function, a call through a computed callee such as
  `handlers[k]`) keeps `<module>` and is not walked. So are core files,
  whose module-state rules read `<module>`, and Python lambdas and Rust
  closures.
- A function expression or callback nested in a named function keeps the
  outer name, and an arrow function declared with `const`, `let` or `var`
  takes its own name at any depth, as before.

Upgrading from a gate that keyed these callbacks `<module>`: a decision
inside one moves to the new name, and its body may add `pingpong` sites.
The gate reports each old line as `is listed but no such decision exists`
and each moved site as `is a shell decision and is not listed`. When some
sites of an old key stay `<module>` (in an immediately called function,
say), that key reports `appears a different number of times than it is
listed` instead.

1. Run the gate with the decision list.
2. For each moved site, change the `declaration` field of one old line from
   `<module>` to the name the new problem line shows, and keep the reason.
   Rewrite only as many lines as sites moved.
3. Fix or list each new `pingpong` site, with its reason.

## Output and exit codes

- `PROBLEM:` lines come in this order:
  1. Core violations, by file and line:
     `PROBLEM: <file>:<line>: core <rule>: <detail>`.
  2. The emptiness problems.
  3. The list's problems, sorted by key (file, declaration, expression,
     kind), not by line:
     `PROBLEM: <key> <problem> [<file>:<line>, ...]`. The key is
     TAB-separated. To make an entry, drop `PROBLEM: ` and everything after
     the kind, then add a TAB and the reason.
- Then the summary `core-violations N, shell-decisions N (listed N), problems
  N`.
- Then `core-shell-gate: FAILED: ...` when there are problems.
- Last, `core-shell-gate took <duration>`.
- Exit codes:
  - `0`: no problem.
  - `1`: one or more problems.
  - `2`: a tool error. `core-shell-gate: ...` goes to stderr, and there is no
    verdict.
