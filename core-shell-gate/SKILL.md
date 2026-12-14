---
name: core-shell-gate
description: >-
  Check the functional core / imperative shell boundary of Go, TypeScript,
  JavaScript, Python, and Rust code in CI, with the core-shell-gate tool this
  skill ships: the core packages must be pure (no I/O, clock, randomness,
  goroutines, package state, or functions and interfaces passed in), and the
  shell packages may branch only on plumbing and the core's answers; any other
  shell decision needs a line with a reason in `shell-decisions.txt`. Use it
  when the user mentions core-shell-gate, a core/shell or FCIS gate,
  `shell-decisions.txt`, a `PROBLEM: ... is a shell decision and is not
  listed` or `PROBLEM: ... core symbol` line, business logic leaking into
  handlers, adapters or `main`, `time.Now` or an interface smuggled into a
  pure package, or asks whether a package is really "values in, values out".
  It covers diagnosis, adoption with a ratchet, red gates, and auditing the
  reasons. Not for import-graph linters (depguard, go-arch-lint), DI
  frameworks, mutation testing (use mutation-sweep), or general code review.
license: MIT
metadata:
  provenance: original
---

# Core / shell gate

"Functional core, imperative shell" is easy to agree with and easy to erode.
A handler grows an `if`, a pure package grows a `time.Now()`, and the tests
still pass. This gate makes the boundary a check that fails: it checks the core and shell you name. Go uses type information. TypeScript,
JavaScript, Python and Rust use syntax trees and static import bindings.

- **Core**: values in, values out. No I/O, no clock, no randomness, no
  goroutines or channels, no package state, and no behaviour passed in as a
  function or an interface the shell could implement.
- **Shell**: reads through its adapters, calls the core, and acts on what the
  core decided. It may branch on plumbing (`err != nil`, `v, ok := m[k]`,
  `errors.Is`) and on the core's answers. Every other branch is a decision, and
  a decision in the shell needs a reason someone wrote down.

The single-binary CLI is in `assets/core-shell-gate/`. It is itself split into
a pure core (`core/`) and a shell (`.`), and it passes its own gate.

## How it sits next to the other gates

| gate | checks | by |
| --- | --- | --- |
| provable-glossary | the glossary against a formal model | Lean, Quint |
| **core-shell-gate** | the core is pure, and the shell decides nothing unlisted | syntax trees, Go types, a reasoned list |
| mutation-sweep | the core's tests notice a flipped decision | operator mutants, a reasoned list |

They use the same decision operators. When you move an `if` from the shell to
the core, `shell-decisions.txt` loses a line and mutation-sweep gains a
mutant for the core's tests to catch. Run this gate before the sweep in
`just check`: it takes seconds, the sweep takes minutes.

## When it fits

- A Go module with at least one package meant to be pure decision logic, and
  packages around it that do the I/O. The boundary is per package: name whole
  packages with `-core` and `-shell`. Files inside one package are not split.
- A Rust, Python or JavaScript-family project with separate core and shell source files or directories.
- Someone wants the split kept, not just drawn once.

It does not fit a module with no core yet. Then the pre-flight report is the
deliverable: it says what a core would hold.

For a project with a provable glossary, save the successful output of
`lake exe claims anchors` to a TSV file and pass `-glossary-anchors FILE`.
The gate checks literal assertions in the selected files and lists positive
shell placements as `anchor`. Record why the term belongs at that boundary.
A positive anchor in a source file of the module that neither `-core` nor
`-shell` selects stops the gate (exit 2) and names the file: add its package
or file to one of them. Test files and files the build ignores are left out.
In Go, a package with no source for the gate's `GOOS` cannot be selected, so
an anchor there always stops the gate. See the tool contract for
repository-relative paths, negative anchors, and which files count.

## Pre-flight diagnosis (read-only, before adding the gate)

Change no file. Run the tool against the packages you would name, with an
empty list (`: > /tmp/empty-decisions.txt`), and read the code. Report five
sections, and keep what you ran apart from what you only read:

1. **Executed target**: the module, the `-core` and `-shell` patterns, the
   commit and whether the tree was clean, and the exact command.
2. **Observed results**: the summary line; the core violations grouped by rule
   (import, symbol, concurrency, package var, init, input); the shell
   decisions grouped by kind (branch, switch, nesting, pingpong, sql, and anchor) and by function.
3. **Excluded or unexecuted scope**: packages named in neither role, test
   files (never read), what the gate does not see (see "What it does not
   see"), and anything you only read.
4. **Reasons**: for each group, what it means here. A `time.Now()` in the core
   means the core reads the clock; the fix is a `now time.Time` parameter. A
   cluster of `branch` decisions in one handler means a rule lives there.
5. **Open decisions**: what only the owner can decide. For example: which
   package is the core, whether a shell rule moves to the core or stays with a
   reason, whether a violation is a bug.

Do not refactor during a pre-flight, and do not write the list.

On a large module the decisions run to hundreds or thousands of keys. The
count is not the number of business rules: each operator in a condition is
its own `branch` key, so `if a > 0 && b < c` makes three. Do not move groups
in order of size. Sort each function's decisions into four kinds: keep in
the shell (the order of I/O, mutual exclusion, an external format, passing
a failure on), move to the core (a limit or an accept/reject that values
alone decide), simplify, or delete (a check that repeats one already made).
Most usually stay in the shell.

## Running the tool

```sh
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
go build -C <this skill's directory>/assets/core-shell-gate -o "$tmp/core-shell-gate" .
GOOS=linux GOARCH=amd64 "$tmp/core-shell-gate" -go "$(go env GOROOT)/bin/go" \
  -module <module dir> \
  -core ./internal/lease -shell ./internal/app -shell ./cmd/leased \
  -decisions <module dir>/shell-decisions.txt
```

For TypeScript or JavaScript, run the same binary with `-lang ts` or `-lang js`.
For Python, use `-lang python`. For Rust, use `-lang rust`. Point each role at a file or directory relative
to the project root. Use a separate invocation and decision list for each
language family in a mixed project.

```sh
"$tmp/core-shell-gate" -lang ts -module web -core src/domain -shell src/api \
  -decisions web/shell-decisions.txt
"$tmp/core-shell-gate" -lang python -module backend -core billing/domain -shell billing/api \
  -decisions backend/shell-decisions.txt
"$tmp/core-shell-gate" -lang rust -module billing -core src/domain -shell src/api \
  -decisions billing/shell-decisions.txt
```

These modes parse source without running the target, installing packages, or
loading a type checker. For their import rules, exemptions and limits, see
[the source-language contract](references/tool-contract.md#typescript-javascript-and-python) and the [Rust rules](references/tool-contract.md#rust).

- For Go, build the tool with the same Go as `-go`: it type-checks against the export
  data that `go` builds, and another Go version may not read it.
- In Go mode the gate reads only the files that build for one `GOOS` and `GOARCH`. Pin
  both in the recipe, so a laptop and CI judge the same files. A decision in a
  `_windows.go` file is not seen on Linux; run the gate once more per platform
  that has its own files.
- `-core`, `-shell` and `-allow-import` repeat. In Go mode a pattern is anything
  `go list` takes (`./internal/...`). A pattern in both roles, a pattern that
  matches nothing, a package in both roles, a package that does not build, and
  a package with cgo files are tool errors.
- Pick the roles from what ships. In Go, run from the module directory:
  `go list -deps ./cmd/<binary> | grep -E "^$(GOWORK=off go list -m)(/|$)"` lists the
  module's packages that the binary links. Name the core with `-core` and
  every other one with `-shell`. A core missing from that list does not
  ship in this binary: check it is the core you meant. In TypeScript,
  JavaScript or Python, follow the imports from the entry point that ships
  (the file the deployment runs) in the same way. In Rust, follow the `mod`
  declarations that the release build compiles for the target you ship,
  not those under `#[cfg(test)]` or another target's `cfg`.
- With `-glossary-anchors`, in any language, a file that holds a positive
  anchor must be in `-core` or `-shell` if the gate would read it once
  selected. A file the gate skips needs no role: `x_test.go` in Go, or a
  file under `tests/` in the other languages
  ([anchor placement](references/tool-contract.md#glossary-anchor-placement)).
- `-allow-import <path>` lets the core import a package beyond the pure
  standard library (`go/ast` for a tool, a pure in-house library). The core
  packages may always import each other.
- The list must exist; start with an empty file.
- Exit `0`: no problem. Exit `1`: problems, listed as `PROBLEM:` lines with a
  summary `core-violations N, shell-decisions N (listed N), problems N`. Exit
  `2`: the gate could not judge (a flag, the list's format, a build or type
  error); fix the cause and run again. A `2` says nothing about the boundary.

The rules, the exemptions, and the list format are exact in
[references/tool-contract.md](references/tool-contract.md).

## Adding the gate with a ratchet

An existing module rarely starts clean. Add the gate so it is green today and
can only get stricter.

1. Run the pre-flight and agree with the owner which packages are the core and
   the shell.
2. Fix the core violations, or shrink `-core` to the packages that are pure
   today. A core violation has no list: there is no reason that makes reading
   the clock in the core acceptable. Each fix is its own commit, under tests.
3. Copy the unlisted shell decisions into `shell-decisions.txt`. A
   `PROBLEM:` line holds the key, TAB-separated: drop `PROBLEM: ` and
   everything after the kind, then append a TAB and a reason. The lines come
   sorted by key, not by line number; the `[file:line]` at the end says where
   each one is. Where the decision should move to the core but cannot move
   yet, the reason names the issue that will move it
   (`moves to lease in #123`).
4. Add a `just` recipe that builds the tool and runs it, put it in `check`, and
   run it in CI before any slower gate.
5. Then move decisions one at a time. When a decision moves to the core, the
   gate reports its line as `is listed but no such decision exists`: delete
   the line in the same commit. The list only shrinks unless someone adds a
   line with a reason, which review sees.

## Working a red gate

Take the `PROBLEM:` lines one at a time.

- **`core import`**: the core imports something outside the pure standard
  library. Move the I/O to the shell and pass the value in. Add
  `-allow-import` only for a package that is itself pure, and say why in the
  recipe.
- **`core symbol`**: the core calls `time.Now`, `fmt.Println`, `os.*`, a timer
  method, the global `math/rand`, or `print`. Take `now time.Time` (or the
  value read) as a parameter. `fmt.Fprintf` fails even into a
  `strings.Builder`; write `b.WriteString(fmt.Sprintf(...))` instead.
- **`core concurrency`**: `go`, `select`, a channel. Concurrency is the
  shell's job; return the decision and let the shell schedule it.
- **`core package var`** or **`core init`**: package state. Pass it in, or
  make it a constant. Sentinel errors (`var ErrX = errors.New("...")`) are
  allowed. A `String` method generated by `stringer` keeps its table in a
  package var (`_Status_index`), so it fails too: write the `String` method
  by hand with a `switch`.
- **`core input`**: an exported function takes a function, an interface the
  shell could implement, or a type parameter that allows a function, or the
  core asserts an `any` to one. That is behaviour passed in. Pass the values
  the behaviour would have produced instead. A sealed interface (every method
  unexported) is a sum type and is fine.
- **`... is a shell decision and is not listed`**: ask what the condition
  decides, in domain terms. A business rule ("a refund over 10,000 needs a
  second approver") moves to the core: write the core's test first, move the
  condition, and let the shell act on the answer. A rule that belongs to the
  shell (CLI usage, an HTTP retry policy, a transport limit) gets a line with
  a reason. A fake that the shipped binary links (an in-memory adapter a
  flag selects) is shell code like any other: give its lines a reason that
  says it is the fake, or take the fake out of the binary. Count the fake's
  lines apart from the rest when you report.
- **`... is listed but no such decision exists`**: the decision moved or the
  code changed. Delete the line. If the code changed, the new decision shows
  as unlisted: judge it fresh; do not copy the old reason over.
- **`pingpong`**: trace what chooses the next I/O target. When both inputs
  can be read independently, preserve error order and move any business
  calculation into a tested core operation on the collected values. When
  the first core result selects which input the shell may read, preserve
  that sequence. Name the result and the dependent read in the exception.
- **`sql`**: name the decision the query makes. Move a business cutoff to a
  tested core function when the shell can fetch the underlying values.
  For a conditional write, check what happens if another writer changes the
  row between a read and an update. Keep a required atomic guard on the
  write and explain which concurrent change the guard protects.
- **`anchor`**: follow the term in the glossary export to its literal in
  the selected source. For an adapter entry point, record the external
  contract it implements and where its business decision lives. If the
  anchor already moved to the core, remove its stale shell exception.
- **`... appears a different number of times than it is listed`**: the same
  condition was copied or removed. List it as many times as it appears, each
  with its reason, or remove the copies.
- **`the core makes no decision`** or **`no shell package calls ... the
  core`**: the patterns point at the wrong packages, or the core is an empty
  shell of types. Fix the patterns; a gate over nothing must not pass.

## Auditing the reasons (the second layer)

The gate is deterministic: it cannot tell a real reason from an excuse. "Moved
later", "legacy", or "needed here" on a line that encodes a business rule turn
the list into a place where rules hide. So review the list with fresh eyes:

1. Give a reviewer who did not write the list (a fresh-context subagent, or a
   person) only `shell-decisions.txt` and the code at each `[file:line]`.
2. Ask, for each line: is this a business rule, or does it belong to the
   shell? Is the reason specific and true? Is there an issue for each "moves
   later"? Trace any claimed dependency to the value actually used by the
   shell. Cite the source location that supports or contradicts the reason.
3. Treat every "business rule" answer as a finding for the owner. Do not
   rewrite reasons to make the review pass.

For a read-only release audit, capture
`git status --porcelain=v1 --untracked-files=all` before and after the review. Report whether the
tracked or untracked state changed alongside the gate result.

Do this when the gate is added, when the list grows, and before a release.

## What it does not see

- Unexported struct fields that hold functions, and functions or interfaces
  nested inside a parameter's struct type.
- The shell's type switches and `select` statements, and `for` loop
  conditions without an operator (`for rows.Next()`).
- A shell helper's parameters: `func apply(d lease.Decision) { if d.Retry ...
  }` counts as a decision, because the gate cannot prove where `d` came from.
  List it, or act on the answer where the core returned it.
- A core answer the shell changes through another name for it: a copied
  pointer (`q := p; q.Retry = force`), a slice or map copied out of it
  (`s := d.Items; s[0].Retry = force`), or a pointer method (`d.Normalize()`).
  `if p.Retry` or `if d.Items[0].Retry` after that still counts as acting on
  the core's answer.
- The local time zone. `time.Unix`, `time.UnixMilli`, and `time.UnixMicro`
  give times in `time.Local`, and `time.Parse` reads `time.Local` for a zone
  abbreviation such as `MST`. A core that formats one, or reads its hour,
  depends on the machine. Call `.UTC()`, or use `time.ParseInLocation` with a
  location the shell passes in.
- Files that do not build for the `GOOS` and `GOARCH` the gate runs with, or
  that build only with cgo (the gate reads a build without cgo).
- Dynamically assembled SQL. In Go, a call through a func-typed variable or
  field, and I/O behind an `io.Reader` handed to a pure package
  (`json.NewDecoder(r).Decode`), are not I/O; an interface with no side
  effects (`sort.Interface`, `hash.Hash`) and `context.Context` methods
  are, and so is a pure helper in a module package left out of `-shell`:
  name every package that is not core with `-shell`. In TS/JS, Python and
  Rust, a method
  call on a parameter or a local that is not awaited is not I/O. A Python
  lambda or a Rust closure is not walked unless a named function holds it;
  a TS/JS callback with no name, such as an Express route handler, is
  walked under the name of where it sits (`post /orders`), which changed
  its keys from `<module>` (the tool contract gives the upgrade steps).
  Inspect a
  `pingpong` finding when core calls alternate with I/O on one path: in Go
  any call the core could not make (a port's method, a standard I/O
  package, the clock, a third-party or non-shell package, or a shell
  function that does any of these, also when injected as a parameter); in
  the other languages a call core may not make, an `await`, or a function
  of the file that does either. If the first result determines which input
  the shell must read, record that dependency as the reason. See the tool
  contract for what counts as I/O and the supported control flow in each
  language.

A green gate is a floor, not proof.

## Never

- Never weaken the gate to pass: no editing the tool or its rules, no
  `-allow-import` for an impure package, and no line without a real reason.
- Never move a decision without its tests: write the core's test first.
- Never run the gate on a dirty tree and report it as the branch's result.
