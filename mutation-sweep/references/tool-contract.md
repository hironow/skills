# The tool's contract

This is what the tool in `assets/mutation-sweep/` does (pure Go, `CGO_ENABLED=0`,
standard library plus `github.com/goccy/go-json`). It began as a copy of an
internal tool and has since been refactored into a language-agnostic
functional core + imperative shell with pure mutators and test-runner adapters
for **Go**, **TypeScript / JavaScript**, and **Python**.

What is promised is the command line, the survivor list format, the report
and the exit codes. The Go packages and functions inside the tool are not:
they change without notice. To add mutants of your own, run your own tool
next to the sweep; do not call the sweep's internal functions.

## Core / shell architecture

- **Functional core (pure — values in, values out, no I/O, no ports)**:
  - `sweepcore/`: language-agnostic `SourceFile`, `Key`, `Mutant`, `Outcome`,
    `Language`, and byte splicing (`Edit`, `Apply`, `SpliceMutant`).
  - Root core files (`mutants.go`, `verdict.go`, `verdict_junit.go`,
    `survivors.go`): Go AST mutator (`go/parser`, `go/ast`, `go/printer`),
    `go test -json` event stream verdicts (`ParseEvents`, `Baseline`, `Verdict`,
    `TimedOut`), JUnit XML verdicts including nested `<testsuite>` blocks
    (`JUnitBaseline`, `JUnitJudge`), and survivor list parsing / multiset
    comparison (`ParseSurvivors`, `Compare`). Keeping these pure files in `.`
    lets `just mutation-sweep` (`-package .`) self-sweep them alongside the
    shell.
  - `tsmut/`: TypeScript / JavaScript lexer, type-annotation/generic skipper, and
    precedence-preserving expression mutator.
  - `pymut/`: Python indentation- and f-string-aware lexer and
    precedence-preserving expression mutator.
  - `TestCoreFilesImportNoIO` enforces mechanically that none of the core
    files or packages imports `os`, `os/exec`, `io`, `path/filepath`, `go/build`,
    `context`, `sync`, `net`, or `fake`.
- **Imperative shell and ports (`.` + `testrun/` + `fake/`)**:
  - `Sweep` (`sweep.go`) depends only on `sweepcore.Language` (core) and the
    `TestRunner` port (`Run(ctx, replace) (testrun.Result, error)`).
  - Source discovery adapters: `SourceFiles` (`go/build`), `TSSourceFiles`,
    `PythonSourceFiles`.
  - Test runner adapters: `GoTest` (`go test -overlay`), `BunTest` (`bun test`
    on a staged workspace), `Pytest` (`uv run --no-sync pytest` or
    `<python> -m pytest` on a staged workspace with staged `PYTHONPATH`
    precedence).

## Mutants by language

One site is mutated per mutant. Newlines and surrounding bytes stay in place so
line numbers in failing test stack traces still point at the exact line.
Parentheses are added only when flipping `&& <-> ||` or `and <-> or` would
otherwise regroup the expression.

### Go (`-lang go`, default)

- Files: non-test `.go` files selected by `go/build` (build constraints
  respected).
- Binary operators: `== <-> !=`, `< <-> <=`, `> <-> >=`, `&& <-> ||`.
- `Before` / `After` boundary flips: one-argument value method calls
  `x.Before(y)` become `!x.After(y)` (`Before -> !After`, shifting `<` to `<=`)
  and `x.After(y)` become `!x.Before(y)` (`After -> !Before`, shifting `>` to
  `>=`). A receiver that is a bare name is flipped only when the package
  declares the name: a local in scope (receiver, parameter, result, type
  parameter, or a variable, constant or type declared in a function), or a
  top-level var, const, type or function in any of the swept files (a method
  name does not count). Any other bare name is an import's (`time.After(d)`,
  `clock.After(d)` from `example.org/clock/v2`), a name a dot import brings
  in, or cgo's `C`, and is skipped; so a call on a dot-imported value is not
  flipped. In a file that imports `"C"`, a `C` that is not a local is cgo's
  even when the package also declares `C` (cgo removes the import before the
  compiler checks names), so it is skipped too. Also skipped: variadic `...` calls, other arities (such as
  method expressions `time.Time.Before(a, b)`), standalone/defer/go statements,
  chained method/field calls (`q.After(x).Limit(1)`), and multi-value
  assignments (`v, err := q.Before(x)`). A receiver that is a selector, call
  or index (`s.deadline.Before(now)`) is flipped. Matching is syntactic (no
  type loader).
- `!` drops: every `!x` becomes `x` (`drop !`; the expression key is `!x`).
  The inner `!` of `!!x` or `!(!x)` is not dropped, because that makes the
  same program as dropping the outer one.
- `Equal` negations: a selector call named `Equal` with at least one argument
  (`x.Equal(y)`, `bytes.Equal(a, b)`) becomes `!x.Equal(y)`
  (`Equal -> !Equal`). Skipped: the same positions the `Before` / `After`
  flips skip (statements, `defer` / `go`, chained calls, multi-value
  assignments), variadic `...` calls, a bare `Equal(a, b)`, and an `Equal`
  that is already the operand of `!` (its `drop !` mutant behaves the same).
  Matching is syntactic: an `Equal` that returns no `bool` makes a mutant
  that does not build, which is a tool error (exit 2), never a catch.
- `min` / `max` swaps: a call of the builtin `min` or `max` with at least two
  arguments (`min(a, b)`, `(max)(a, b, c)`) becomes a call of the other one
  (`min -> max`, `max -> min`; the expression key is the call). A package
  gets no swaps, and no error, when any swept file uses the name `min` or
  `max` for anything but a call's function, a selector's name (`r.min`), a
  struct field, an interface method or a method's name: a declaration, a
  parameter or result, an assignment, a value (`f := max`), or a composite
  literal key (`T{min: 1}`, which the syntax does not tell apart from a map
  key variable). A green sweep of such a package says nothing about its
  `min` and `max`. A `min` or `max` that only a `_test.go` file declares is
  not seen, so calls to it are swapped as if they were the builtins.
- Condition negations: the condition of an `if`, of a `for` that has one,
  and each expression of a `case` in a `switch` with no tag becomes
  `!(cond)` (`negate`; the expression key is the condition as written, and
  `(ok)` becomes `!(ok)`). Skipped when the root, parentheses aside, already
  has a mutant of its own: a comparison or logical operator (`if n > 0`,
  `if a && b`), a `!` (`if !ok`), a `Before` / `After` call that is flipped,
  or an `Equal` call that is negated. So `if clock.After(d)` on an import's
  `clock` is negated, and the operands of `&&` and `||` are not negated one
  by one. A tagged `switch` compares values and a type switch lists types,
  so neither is touched. A negated `for` condition can loop forever; that
  mutant is caught by the timeout. Matching is syntactic: negating a
  constant case of a switch with no tag can repeat another constant case
  (`case false:` becomes `!(false)` beside `case true:`), which does not
  build and is a tool error (exit 2), never a catch.

### TypeScript and JavaScript (`-lang ts` or `-lang js`)

- Files: `.ts`, `.js`, `.mjs`, `.cjs` under `-package`, excluding `.tsx`/`.jsx`,
  `.d.ts`, `*.test.*`, `*.spec.*`, `*_test.*`, `__tests__/`, `node_modules/`,
  `dist/`, `build/`, and `coverage/`.
- Operators: `=== <-> !==`, `== <-> !=`, `< <-> <=`, `> <-> >=`, `&& <-> ||`.
- `!` negations: every prefix `!x` becomes `!!x` (`! -> !!`; the expression
  key is `!x`). The value is the opposite boolean and the parse stays the
  same, where dropping the `!` could join two tokens (`return!x`) or change
  where a statement ends. The inner `!` of `!!x` is not negated, because that
  makes the same text as the outer one; both of `!(!x)` are. A `!` before
  `function`, `async function` or `class` is not negated, even where its
  value is used (`return !function () { ... }()`): the common statement
  `!function () { ... }()` discards the value. The `!` of a non-null
  assertion (`x!`) or a definite assignment (`let x!: T`) is not an operator.
- `Math.min` / `Math.max` swaps: a call of `Math.min` becomes a call of
  `Math.max` and the reverse (`min -> max`, `max -> min`; the expression key
  is the call). A call with exactly one argument that is not a spread is
  skipped, because both return that argument; a call with none is swapped
  (`Infinity` against `-Infinity`). A file gets no swaps, and no error, when
  it uses the name `Math` other than before a dot (a declaration, an import
  such as `import { x as Math }`, a parameter, an object key, a type), since
  that `Math` may not be the builtin. Optional chaining is a dot here, so
  `Math?.min(a, b)` and `Math.min?.(a, b)` are swapped too. A
  `Math` after a dot (`x.Math.min`) is a property, and
  `Math.min.apply(null, xs)` is not a call of `Math.min`.
- Condition negations: the condition of an `if` or a `while` (also the
  `while` of `do ... while`), and the middle of a `for` head that has one,
  becomes `!(cond)` (`negate`; the expression key is the condition as
  written, types aside; a type in it stays, so `if (x as boolean)` becomes
  `if (!(x as boolean))`). Skipped when the root, parentheses aside, already
  has a mutant of its own: a comparison or logical operator
  (`if (a === b)`), a `!` that is negated (`if (!ok)`), or a `Math.min` /
  `Math.max` call that is swapped. An operator that binds looser stands
  above them (`?:`, an assignment, `,`, `=>`, `??`), so `if (a ?? b === c)`
  is negated. A `for ... of` or `for ... in` has no condition. A ternary,
  the cases of `switch (true)` and the operands of `&&` and `||` are not
  negated. The statement is found from the bracket around it, so a method
  named `if` in an object literal or class body is never negated, and
  neither is a statement in a `{` after `:` (a braced `case` body or
  labelled block), which looks the same as an object literal after a
  ternary's `:`. A negated `while` or `for` condition can loop forever; that
  mutant is caught by the timeout.
- Skipped constructs: comments, strings, regex literals, static template text
  (interpolated `${...}` expressions *are* mutated), `interface` / `type` /
  `import type` / `export type` declarations, `: Type` annotations, `as Type` /
  `satisfies Type`, and generic `<...>` parameters and call arguments.
  An optional method (`m?(): T`) or a member without a type inside `<...>`, a
  `const` type parameter, and `f<<T>(...) => U>` are not recognized: their `>`
  becomes a mutant that does not parse, a TOOL ERROR. `f(a < b, c > (d))` counts
  as type arguments, as Bun reads it.
- Declarations: `function name`, `Class.method`, top-level `const`/`let`/`var`
  binding name, or `<module>`.

### Python (`-lang python` or `-lang py`)

- Files: `.py` under `-package`, excluding `test_*.py`, `*_test.py`,
  `conftest.py`, `tests/`, `test/`, `.venv/`, `venv/`, and cache directories.
- Operators: `== <-> !=`, `< <-> <=`, `> <-> >=`, `and <-> or`,
  `in <-> not in`, `is <-> is not`.
- `not` negations: every `not x` becomes `not not x` (`not -> not not`; the
  expression key is the `not` and its operand, up to the next `and` or
  `or`). As in TypeScript, the value is the opposite `bool` and the parse
  stays the same. The inner `not` of `not not x` is not negated; both of
  `not (not x)` are. `not in` and `is not` are operators of their own.
- `min` / `max` swaps: a call of the builtin `min` or `max` with at least
  one argument (`min(xs)`, `max(a, b, key=k)`) becomes a call of the other
  one (`min -> max`, `max -> min`; the expression key is the call). A call
  with none is skipped: both raise `TypeError`. A file gets no swaps, and no
  error, when it uses the name `min` or `max` for anything but a call (the
  name right before its `(`) or an attribute (`s.min`): a `def` or `class`,
  an assignment, an import, a parameter, a value (`key=min`, and also
  `(min)(xs)`, which Go mode swaps from its syntax tree) or a keyword
  argument (`f(min=1)`). A name
  that `from m import *` brings in is not seen, so calls to it are swapped as
  if they were the builtins.
- Condition negations: the condition of an `if`, an `elif` or a `while`
  becomes `not (cond)` (`negate`; the expression key is the condition as
  written). The text goes right after the keyword, so `if x:` becomes
  `if not ( x):` and `if(x):` becomes `if not ((x)):`. Skipped when the
  root, parentheses aside, already has a mutant of its own: `and` or `or`,
  a leading `not` that is negated, a comparison, or a builtin `min` / `max`
  call that is swapped. A conditional expression, a `lambda`, `:=` or a
  tuple stands above them, so `if value := a == b:` is negated. Only a
  keyword that starts a logical line heads a statement: the `if` of
  `a if b else c`, of a comprehension and of a `match` guard is not
  negated. A negated `while` condition can loop forever; that mutant is
  caught by the timeout.
- Chained comparisons (`0 <= v < x`) share the full chain as their expression
  key and flip each comparison operator in source order without inserting
  parentheses that would break Python chaining semantics.
- Skipped constructs: `#` comments, strings (f-string `{...}` expressions *are*
  mutated; format specs after `:` are skipped), and `for ... in` iteration
  keywords (both loops and comprehensions).
- Declarations: `def name` / `async def name`, `Class.method`, module-level
  assignment target, or `<module>`.

## Running one mutant and workspace isolation

- **Working tree is never written** in any language:
  - **Go (`-go <bin>`)**: `go test -json -count=1 -vet=off -failfast -timeout=2m -overlay <overlay.json> <package>`.
  - **TypeScript / JavaScript (`-bun <bin>`)**: stages `-module` into a fresh
    temporary directory (omitting `.git` and tool caches, symlinking
    `node_modules`, `.venv`, and `venv`), writes the mutated file only inside the staged
    copy, and runs `bun test --preload=<run dir>/mutation-sweep-memcap-preload.ts --bail --timeout=<ms> --reporter=junit --reporter-outfile=<junit.xml> [target]`
    (where `target` is `-tests` if given, otherwise `-package` when not `.`).
  - **Python (`-uv <bin>` or `-python <bin>`)**: stages `-module` the same way,
    prepends the run's directory (which holds the memory watcher),
    `<staged>/src` (if present) and `<staged>` to `PYTHONPATH` so editable
    `.pth` installs never shadow the staged mutant, and runs
    `uv run --no-sync pytest -p mutation_sweep_memcap -x -o cache_dir=.pytest_cache --junit-xml=<junit.xml> [-tests]`
    (or `<python> -m pytest ...` when `-python` is given without `-uv`).
- After a Bun or pytest run exits or is stopped, the sweep waits at most 5 s
  for its output to close (a process the run started may still hold it),
  then closes the pipes. A run that exited 0 is then judged by its exit and
  its report as usual, with a line on stderr that says the pipes were closed.
- On Unix a Bun or pytest run starts in a process group of its own. Stopping
  it, at its timeout or when the sweep stops, kills the group, and once it
  has exited the sweep kills what is left of the group, so the processes it
  started (python under `uv run`) end with it. On Windows, stopping it runs
  `taskkill /T /F` on its process tree; a process still running after the
  run exits by itself is left. Windows is not checked on CI yet.
- Still left behind: a process that starts a session or group of its own; a
  Go run's test binary, which ends at its own `-timeout`; every run when the
  sweep itself is killed or quits (SIGKILL, SIGQUIT); and, in theory, a group
  whose processes have all ended can be taken by a new process in the instant
  before that last kill.
- The child environment always drops `GOFLAGS`, `GOGC` (with `GOGC=off` a
  run would seem to use its whole memory cap) and every variable whose name
  starts with a `-scrub-env` prefix (repeatable; empty prefix refused).
- The sweep keeps each source file once. A mutant holds a reference to that
  shared file and its own edits; each worker builds the one mutated file it
  runs, so listing many mutants of a large generated file does not hold a
  copy of the file per mutant.
- Each Go run, the baseline included, gets a memory watcher added only
  through the overlay: a package `zz_mutation_sweep_memcap` under the
  package directory, imported by a test file
  `zz_mutation_sweep_memory_cap_test.go`. It is initialized before the
  package under test, so a package variable that grows without end is
  stopped too. It starts no goroutine (a leak check would see one): it sets
  the Go memory limit to the cap and, at every GC, reads `runtime/metrics`
  (total minus released) from a finalizer. Past half the cap it writes
  `half <used> <cap>` to the run's mark file; past the cap it writes
  `exceeded <used> <cap>` and exits 3. A check a finalizer queued can still
  be waiting when the process ends, so the test file also has an example,
  `Example_zzMutationSweepMemoryCap`, that makes the same check once more:
  its empty output comment makes go test run it after every test function.
  Examples in an external test package (`foo_test`), or in a file whose name
  sorts after it, run later still: memory that only they grow past the cap is
  seen only if a finalizer's check runs in time. That example's `pass` is what
  tells a run checked inside the cap from one never checked. Since go test
  compares an example's output, a run that writes to standard output after its
  tests fails it with a `got:` report and exit 1; that failure alone still
  counts as the tests' pass, even when a `TestMain` also returned 1 after
  `m.Run` (a leak check, say), since go test then reports no test of its own
  as failed. The mark file's path
  reaches it
  through `MUTATION_SWEEP_MEMORY_MARK`, so its source is the same for every
  run of a sweep and go builds it once. A file of either name on disk is a
  tool error. It builds in a module that declares any go version and
  needs a Go 1.19 or later toolchain.
- Each pytest run gets a watcher plugin, `mutation_sweep_memcap.py`, written
  to the run's directory and loaded with `-p`, before conftest files and
  collection. A thread started with `_thread`, which `threading.enumerate()`
  does not list, measures every 10 ms: macOS `phys_footprint`, Linux VmRSS
  plus VmSwap, Windows PrivateUsage. It writes the same `half` and
  `exceeded` lines and exits 3. On Linux it also sets the data limit
  (`RLIMIT_DATA`) to twice the cap, keeping a lower limit set before, so one
  C call that holds the GIL (`bytearray(n)`, `[0] * n`) fails with
  MemoryError instead of passing the cap unseen.
- A pytest run that pytest-xdist would split into worker processes (`-n` on
  the command line, in `PYTEST_ADDOPTS` or in the ini file) is a tool error
  before any test runs: each worker holds memory of its own, more than one
  cap covers. Run the sweep with `PYTEST_ADDOPTS='-n 0'`.
- Each bun test run gets a watcher: the sweep writes
  `mutation-sweep-memcap-preload.ts` and `mutation-sweep-memcap-worker.ts` to
  the run's directory and passes the first with `--preload`. The preload
  starts the watcher in a Worker and unrefs it, so a run that ends does not
  wait for it. The Worker measures at start and then every 10 ms on its own
  thread, so a synchronous loop in a test cannot hold it up: macOS
  `phys_footprint` (`proc_pid_rusage` through `bun:ffi`), Linux VmRSS plus
  VmSwap, Windows the working set (`process.memoryUsage.rss()`). It writes the
  same lines and kills its own process past the cap.
- The sweep also samples Bun's process every 10 ms, including during project
  preloads. On macOS the pytest plugin publishes its interpreter PID so the
  sweep can sample its footprint while a native call holds the GIL, including
  under `uv run`. Both paths record half-cap observations and stop the owned
  command tree on an observed overrun. Memory can rise and fall between samples.
- Limits of the watchers include:
  - on Windows, a Python C call that prevents the watcher thread taking the GIL;
  - on Windows, a Bun run's memory that Windows trimmed from its working set
    under pressure;
  - other processes spawned by the monitored interpreter;
  - a Bun or pytest run on a platform other than macOS, Linux and Windows,
    and an internal watcher whose measurement fails. A read error from the
    external sampler on a live process is a tool error.
- `-max-memory` (bytes with an optional K, M or G suffix; default 2G) is the
  memory one run may use. The sweep lowers `-workers` so that workers x cap is
  at most half the machine's memory (darwin `hw.memsize`, linux `sysinfo`
  lowered to the smallest cgroup v1 or v2 limit of the process's cgroup and
  its ancestors, windows `GlobalMemoryStatusEx`; one worker when it cannot tell), and says so
  on stderr, so the report does not change. A cap over half the memory is a
  tool error that names a cap that fits.
- Before reading the sources, the sweep checks their sizes: a file over
  16 MiB, or sources over 256 MiB together, is a tool error that names the
  largest file, since it looks generated or minified. The advice for Go is to
  move it to its own package (a Go package is its whole directory); for
  TypeScript, JavaScript and Python, to narrow `-package`.
- A mutant's key holds its expression's text, so a long expression flipped
  at many sites costs its length once per site. While it lists the mutants,
  the sweep adds up the length of each site's expression; past 64 MiB
  together it stops with a tool error that names the file that gives the
  most, since it looks generated or minified.

## Verdict (each needs positive evidence)

| verdict | Go (`go test -json`) | TypeScript/JS & Python (JUnit XML) |
| --- | --- | --- |
| caught | non-build `fail` event and non-zero exit | JUnit report with `failures + errors > 0` (no `collection failure`) and non-zero exit, or per-run process timeout |
| survived | package `pass`, the watcher's last check `pass`, no `fail`, exit 0; or only that check failed, on its `got:` output report, with exit 1 | JUnit report with `tests > 0`, `failures == 0`, `errors == 0`, exit 0 |
| tool error | build failure (`-vet=off` avoids vet rejections), skipped package, empty/broken stream, exit-code mismatch, a package `pass` without the watcher's last check | missing/malformed JUnit XML (e.g. `bun test` syntax/compile error), pytest `collection failure` (`SyntaxError` / `ImportError`), `tests == 0`, or exit-code mismatch |

A caught run is reported as a **timeout** when:
- Go: `panic: test timed out after 2m0s` appears and package elapsed `>= 2m`;
- Bun / pytest: the runner's per-run timeout killed the subprocess, or JUnit
  recorded `TimeoutError` with suite elapsed `>= limit`.

A mutant run its memory watcher stopped is caught and reported as **memory**.
A baseline that used more than half the memory cap is a tool error ("raise
-max-memory"), so no verdict depends on noise near the cap.

A run is **cut** when it writes more than 64 MiB to stdout or to stderr, or
leaves a report over 64 MiB: the sweep keeps only the first 64 MiB of each
stream and does not read the report, so a run that writes without end costs
bounded memory: while a kept stream grows, its buffer can take about twice
those 64 MiB. A cut mutant run is caught and reported as **output**; a cut
baseline is a tool error.

The unmutated baseline must have the `survived` shape with at least one
non-skipped test executed (`tests > skipped`); the Go watcher's last check
does not count as a test.

## The survivor list, exit codes, and report

- One file (`mutation-survivors.txt`), five TAB-separated non-empty fields per
  entry: `file<TAB>declaration<TAB>expression<TAB>operator<TAB>reason`. Blank
  lines and `#` comments are ignored.
- Equal keys are compared as multisets (by count).
- `-shard i/n` (1 <= i <= n) sweeps one of n parts. Each part lists all the
  mutants, then deals their keys to the parts in turn, the keys with the most
  mutants first, so any two parts differ by at most one key's mutants. Keys
  with as many mutants go in the order of their FNV-1a hash, so a part is not
  one run of the source. A list entry whose key no mutant has goes to the part
  its hash, modulo n, picks. Every mutant with a key and every entry naming it
  fall in the same part, so the n parts' problems together are the whole
  sweep's, as long as every part sweeps the same mutants: the same commit,
  tool, GOOS, GOARCH, build tags and `-base`. Without `-base` each part runs
  the baseline and fails on 0 mutants or 0 caught by itself, so a small package
  may need fewer parts.
  The first report line says `shard i/n: X of N mutants`.
- `-base DIR` judges only what changed since DIR, a copy of the swept package
  as it was before a change (its non-test files are enough). For Go it keeps
  the declarations whose text is not the same, and for TypeScript, JavaScript
  and Python the files. What stands outside the declarations of a Go file does
  not count: its imports, its build tags and the comments above them. List
  entries for the rest are left out; an entry whose key no mutant has stays,
  and is a problem. With nothing to judge, no test runs and the exit code is
  0; with only listed survivors it is 0 too. It cannot see a weaker test, an
  entry that only left the list, or a change that makes a condition of other
  code useless, so run the whole sweep now and then as well. `-shard` splits
  what is left. The first report line says `X of N mutants are in code that
  changed since the base`.
- Exit codes: `0` pass, `1` survivor mismatch (or 0 mutants, or 0 caught), `2`
  tool error.
- A signal to stop (Ctrl-C, SIGTERM or SIGHUP on Unix; Ctrl-C, Ctrl-Break
  or SIGTERM on Windows; an interrupt elsewhere) stops the sweep: it stops
  the runs in flight, judges none of them, starts no new run (nothing is
  staged or listed for one), and exits `2`.
- Report (always in source order regardless of `-workers`): `survived`,
  `timeout`, `memory` and `output` lines, `PROBLEM:` lines,
  `mutants N, caught N (M by timeout), survived N (listed N), problems N`
  (with `, N by memory` and `, N by output` after the timeouts when not 0),
  and
  elapsed wall time.
