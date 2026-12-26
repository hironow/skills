---
name: mutation-sweep
description: >-
  Mutation testing for Go, TypeScript/JavaScript, and Python decision code, with
  the mutation sweep tool this skill ships: flip each comparison, boundary, and
  logical operator one site at a time, require the target's own tests to fail
  for every mutant, and keep the survivors no test can catch in a reviewed list
  with a reason. Use it whenever the user mentions a mutation sweep,
  mutation testing or a mutation gate for Go (`go test`), TypeScript/JavaScript
  (`bun test`), or Python (`uv run pytest` / `pytest`), `just mutation-sweep`,
  a survivor, `mutation-survivors.txt` or a `PROBLEM: ... survived and is not
  listed` line, or asks whether passing tests or high coverage would really
  notice a wrong comparison, boundary or guard. It covers adding the gate to a
  repository, working a red sweep, deciding whether a package fits (pure
  decision core or mixed with I/O), and making a slow sweep fit a CI time
  limit. Not for configuring third-party frameworks (Stryker, PIT, mutmut),
  fuzzing, property tests, or flaky tests.
license: MIT
metadata:
  provenance: original
---

# Mutation sweep

A test suite that passes says the tests agree with the code. It does not say
the tests would notice if the code were wrong. A mutation sweep asks that
directly: break the code in one small place, run the tests, and see whether one
fails. A mutant no test notices is a decision nobody is checking.

The skill and its bundled single-binary CLI (`assets/mutation-sweep/`) separate
a **language-agnostic core and shell** (survivor list comparison, parallel
worker orchestration, timeout accounting, report and exit-code contract) from
**per-language mutators and runner adapters** for Go, TypeScript/JavaScript,
and Python.

## When it fits (all languages)

- The target is a **pure decision core**: values in, values out, no I/O, tests
  that run in under a second. The sweep runs the target's test suite once per
  mutant, so a slow or flaky suite makes it useless.
- The decisions are written as comparisons, boundaries, and boolean logic
  (deadlines, thresholds, membership/identity checks, state checks, guards).
- Somebody will pay for a wrong decision: money, data loss, a missed stop.

It does not fit an adapter, an HTTP/UI handler, or anything whose tests need a
network, a wall clock, or a container. Move the decision into a pure package or
module first.

## Pre-flight diagnosis (before running a sweep)

Before running a sweep — and especially when a module mixes decision logic
with I/O or sits beside external simulation suites — run a read-only diagnosis
instead of silently declaring the target out of scope or starting an
unrequested refactor. Report these five items separately, keeping **static
concerns** distinct from **observed failures**:

| Check | What to report |
| --- | --- |
| Decision vs. side-effect separation | Target functions and any dependency on filesystem, network, clock, randomness, or shared state. Separate "dependency exists" from "observed flakiness". |
| Execution unit | The tool runs the entire configured test suite per mutant (never one function). Note if pure functions share a package or test suite with an I/O shell whose tests run every time. |
| Test scope | Distinguish the unit tests the sweep runs (`-package` / `-tests`) from cross-package simulations, E2E suites, markers, or environment-gated tests that skip. |
| Mutation blind spots | Name the safety-critical decisions the language's operator set cannot mutate (for example arithmetic, constants, or deleted statements). |
| Verdict & cost | Baseline pass, structured-report + exit-code alignment, per-mutant timeout policy, and measured vs. unmeasured runtime (flag heavy fixtures or slow interpreter startup). |

Structure every applicability or sweep report into five explicit sections so
maintainers can act without guessing:

1. **Executed target** (language, package/test paths, and commit/tree state)
2. **Observed results** (mutants, caught, how many of those only by the timeout, survivors)
3. **Excluded or unexecuted scope** (skipped tests, cross-package simulations, unmutated operators)
4. **Reasons** (why each item was excluded or not executed)
5. **Open decisions** (items requiring maintainer judgement, such as splitting a pure core or adding `-tests`)

## What the sweep does

1. Lists every flippable decision site in the target's non-test source files
   and builds one mutant per site:
   - **Go (`-lang go`, default)**: `== <-> !=`, `< <-> <=`, `> <-> >=`,
     `&& <-> ||`, one-argument `x.Before(y) -> !x.After(y)` /
     `x.After(y) -> !x.Before(y)` (skipping package-qualified calls such as
     `time.After(d)` and standalone statements), `!x -> x`,
     `x.Equal(y) -> !x.Equal(y)`, the builtin `min(a, b) <-> max(a, b)`
     (skipped in a package that uses either name for something else), and
     `cond -> !(cond)` for the whole condition of an `if`, a `for` or a
     `case` of a `switch` with no tag (skipped when the condition's root
     already has one of the mutants above).
   - **TypeScript / JavaScript (`-lang ts` or `-lang js`)**: `=== <-> !==`,
     `== <-> !=`, `< <-> <=`, `> <-> >=`, `&& <-> ||` across `.ts`, `.js`,
     `.mjs`, `.cjs` (skipping TypeScript type annotations/generics, `.d.ts`,
     JSX/TSX, regex literals, and static template text while mutating `${...}`
     expressions), `!x -> !!x` (skipping a `!` before a function or class),
     `Math.min(a, b) <-> Math.max(a, b)` (skipped in a file that uses the
     name `Math` for something else), and `cond -> !(cond)` for the whole
     condition of an `if`, a `while` or a `for` (skipped when the
     condition's root already has one of the mutants above).
   - **Python (`-lang python`)**: `== <-> !=`, `< <-> <=`, `> <-> >=`,
     `and <-> or`, `in <-> not in`, `is <-> is not` across `.py` (preserving
     chained comparisons such as `0 <= x < 10`, mutating f-string `{...}`
     expressions, and skipping `for ... in` iteration clauses),
     `not x -> not not x`, the builtin `min(xs) <-> max(xs)` (skipped in a
     file that uses either name for something else), and
     `cond -> not (cond)` for the whole condition of an `if`, an `elif` or a
     `while` (skipped when the condition's root already has one of the
     mutants above).
2. Runs the unchanged target once. It must pass with at least one executed
   (non-skipped) test, or the sweep is a tool error.
3. Runs the test adapter once per mutant without ever writing to the working
   tree: Go uses `go test -overlay`; TypeScript/JavaScript and Python stage a
   temporary copy of the workspace (omitting `.git` and caches, symlinking
   `node_modules` and `.venv`) with only that one file replaced.
4. Judges each run from the structured report (`go test -json` or JUnit XML)
   **and** the exit code: caught, survived, or tool error. A compile, syntax,
   or collection error is a tool error (`exit 2`), never a catch.
5. Compares the survivors with the reviewed `mutation-survivors.txt` list. Any
   disagreement fails the gate: an unlisted survivor, a listed line that is now
   caught, a key that no longer exists, a different count.
6. Fails when there is no mutant at all, or when no mutant is caught. A sweep
   that checked nothing must not pass.

The exact operators, flags, verdict rules, architecture, and list format are in
[references/tool-contract.md](references/tool-contract.md).

## Running the tool

The tool's source ships in `assets/mutation-sweep/` (pure Go, `CGO_ENABLED=0`,
cross-compiles to Linux, macOS, and Windows). Build it into a temporary
directory and run it for the target language:

```sh
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
go build -C <this skill's directory>/assets/mutation-sweep -o "$tmp/mutation-sweep" .

# Go (default -lang go)
"$tmp/mutation-sweep" -go "$(go env GOROOT)/bin/go" \
  -module <module dir> -package ./internal/lease \
  -survivors <module dir>/internal/lease/mutation-survivors.txt \
  -workers 4 -scrub-env MYAPP_

# TypeScript / JavaScript (bun test)
"$tmp/mutation-sweep" -lang ts -bun "$(command -v bun)" \
  -module <project dir> -package ./src/lease -tests ./tests/lease.test.ts \
  -survivors <project dir>/src/lease/mutation-survivors.txt \
  -workers 4 -scrub-env MYAPP_

# Python (uv run --no-sync pytest, or -python <python> for <python> -m pytest)
"$tmp/mutation-sweep" -lang python -uv "$(command -v uv)" \
  -module <project dir> -package ./src/myapp/lease -tests ./tests/test_lease.py \
  -survivors <project dir>/src/myapp/lease/mutation-survivors.txt \
  -workers 4 -scrub-env MYAPP_
```

- The survivor list must exist (`: > mutation-survivors.txt` on the first run;
  its output becomes the work list).
- `-tests` is optional for TypeScript/JavaScript and Python: use it when unit
  tests live in a separate `tests/` tree so each mutant runs only the fast unit
  tests for that decision core, not slow integration suites.
- `-scrub-env PREFIX` (repeatable) drops the target's own test switches from
  the child environment (`os.Getenv`, `process.env`, `os.environ`). `GOFLAGS`
  and `GOGC` are always dropped.
- Exit code `0` is a pass, `1` means the survivors and the list disagree, `2`
  means the tool could not judge (a failing baseline, a syntax/build/collection
  error). A `2` is never a result about the tests; fix the cause and run again.

## Working a failed sweep

Each line is `PROBLEM: file<TAB>declaration<TAB>expression<TAB>flip ... [file:line]`.
Take them one at a time.

1. **Read the condition and say what it protects**, in one sentence, in domain
   terms ("a kept Session is never deleted", "the lease is expired from its
   deadline on"). If you cannot, that is the finding: ask the owner what it is
   for.
2. **Write the test for that sentence**, not for the expression. Give it the
   input where the original and the mutant disagree:
   - a boundary flip (`<` to `<=`, `>` to `>=`, Go `Before` to `!After`,
     `After` to `!Before`): the exact boundary value or instant;
   - `&&` to `||` or `and` to `or` (or the reverse): an input where exactly one
     side is true;
   - Go `!x` to `x`, TypeScript `!x` to `!!x`, Python `not x` to
     `not not x`, or `cond` to `!(cond)` (Python `not (cond)`): an input
     where `x` is true and one where it is false, each with an assertion on
     what the guard decides;
   - Go `Equal` to `!Equal`: a pair that is equal and a pair that is not (for
     `time.Time`, the same instant in two locations is equal);
   - Go or Python `min` to `max`, or TypeScript `Math.min` to `Math.max` (or
     the reverse): arguments that differ (for Python's `min(xs)`, items that
     differ), with an assertion on which one the result is;
   - `==` / `===` / `in` / `is` flips: usually an existing case with a missing
     assertion, a `None` check, or an unexercised membership branch.
3. **Check that the test fails on the mutant and passes on the original.**
   Verify the single mutant in isolation (with `go test -overlay` for Go or a
   temporary copy for Bun / pytest) rather than re-running the whole sweep per
   test. It must fail on the assertion you wrote, not on a panic or a build
   error.
4. **Only a genuinely equivalent mutant goes in the list**, with the reason no
   input can tell it apart ("at exactly 12 characters `hex[:12]` is `hex`").
   Equivalent means the returned values, errors, order and shared data are
   the same for every input, and the callee's own contract still holds (a
   comparison function still returns 0 for equal items). A mutant that
   changes only a cost is not equivalent when the cost is the same on every
   run (an allocation count, the number of items examined): test it against
   a control. Elapsed time is not such a cost. A reason that relies on a
   library's implementation names the version you checked.
   "Hard to test", "covered elsewhere" and "cannot happen in production" are
   not reasons: if the function's inputs can reach it, write the test. Run the
   case you believe is impossible before you write the reason down.
5. **A survivor can be a real defect or a dead condition.** If the mutated
   behaviour looks right, or the condition can never be true, stop and report
   it; a dead condition often marks a defect, such as a check placed after
   another that already returned. Do not delete the condition, do not reorder
   the code, and do not list the mutant to get a green gate. The owner decides
   what the code should do, and until then the red gate is the correct state.

## What counts and what does not

- Only the **configured test target** runs during a sweep, in the caller's
  environment minus `GOFLAGS`, `GOGC` and `-scrub-env` prefixes. A test gated on a
  scrubbed variable, a fixture directory, or a marker/tag skips, and a skip
  catches nothing. Report cross-package or E2E coverage under *Excluded or
  unexecuted scope*, not as "untested across the repository".
- "Any test fails" is enough to call a mutant caught. The sweep does not check
  that the right test failed for the right reason.
- A **timeout** counts as caught by design: a mutant that loops forever has
  changed behaviour. The report prints one `timeout` line per mutant caught
  that way and `caught N (M by timeout)`. Read those lines: a timeout on a
  mutant that cannot loop is a false catch caused by an overloaded machine or
  slow suite, and the fix is a faster suite or fewer workers.
- A run that uses more than `-max-memory` (2 GiB by default) is stopped and
  counts as caught, with a `memory` line; a run that writes more than 64 MiB
  of output is cut and counts as caught, with an `output` line. Read them like
  timeouts: on a mutant that cannot grow memory or output, the cap is too low
  for the suite. A baseline that uses more than half the cap is a tool error
  (raise `-max-memory`), and so is a pytest run that pytest-xdist would split
  (run the sweep with `PYTEST_ADDOPTS='-n 0'`). What the memory watchers
  cannot see is listed in the tool contract.
- Not mutated: a TypeScript `!` before a function or class; calls, except
  a call that is a whole condition, TypeScript `Math.min` / `Math.max`,
  Python's builtin `min` / `max`, and Go's 1-arg `Before`/`After`, `Equal`
  and builtin `min` / `max`; a boolean outside a whole condition
  (`return ok`, an argument, an operand of `&&`, a ternary's condition);
  nullish coalescing `??`; arithmetic; constants; and deleted statements. A
  green sweep is a floor, not proof.

## Keeping it fast

Cost is roughly (mutants) x (one cold test run of the target), divided by
`-workers`.

- Keep the target's unit suite well under a second (`bun test` ~20–50ms,
  `go test` ~0.3–1s, `pytest` scoped via `-tests` ~0.1–0.3s). Scope `-tests` in
  TypeScript and Python to the decision module's own unit test file or folder.
- Separate pure decision cores from I/O shells into their own package/directory
  so adapter tests never run inside the per-mutant loop.
- Run mutants in parallel (`-workers`, typically half the CPU cores). Every run
  uses its own overlay or staged temp workspace, so runs share nothing and the
  report stays in source order.
- On a small machine the sweep lowers `-workers` so that workers x
  `-max-memory` is at most half the machine's memory, and says so on stderr.
  When the suite needs much less than 2 GiB, a lower `-max-memory` keeps more
  workers.
- When one CI job is still too slow, split the sweep across jobs with
  `-shard 1/n` ... `-shard n/n` against the same survivor list. The parts
  together check every mutant once; every part must pass.
- When even the parts are too slow for a required check, let the check judge
  only what the change touches: `-base TMP/PACKAGE`, after
  `git archive BASE PACKAGE | tar -x -C TMP` with BASE the commit that the
  change starts from. Then also run the whole sweep on a schedule: only that
  one notices a test that became weaker, or a condition that a change elsewhere
  made useless.
- Measure the sweep on the CI machine, not only locally, before making it a
  required check.

## Never

- Never weaken the gate to pass: no editing the tool, the operator set, or the
  list's rules, and no listing a survivor without a real equivalence reason.
- Never change production code just to make a mutant disappear.
- Never run the sweep against a dirty tree and report it as the branch's
  result; print the tree's state alongside the sweep.
