# The mutation sweep tool

The single-binary CLI the skill ships: it flips each comparison, boundary, and
logical operator of a **Go**, **TypeScript / JavaScript**, or **Python**
decision package, runs the target's tests against each mutant without touching
the working tree, and holds the survivors to a reviewed list. What it promises
is in [the contract](../../references/tool-contract.md).

It is built, linted across Windows/Linux/macOS, tested, and self-swept in this
repository (`just check` at the root).

Build and run:

```sh
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/mutation-sweep" .

# Go
"$tmp/mutation-sweep" -go "$(go env GOROOT)/bin/go" \
  -module <module dir> -package ./internal/lease \
  -survivors <module dir>/internal/lease/mutation-survivors.txt -workers 4

# TypeScript / JavaScript (bun test)
"$tmp/mutation-sweep" -lang ts -bun "$(command -v bun)" \
  -module <project dir> -package ./src/lease -tests ./tests/lease.test.ts \
  -survivors <project dir>/src/lease/mutation-survivors.txt -workers 4

# Python (uv run --no-sync pytest, or -python <bin>)
"$tmp/mutation-sweep" -lang python -uv "$(command -v uv)" \
  -module <project dir> -package ./src/myapp/lease -tests ./tests/test_lease.py \
  -survivors <project dir>/src/myapp/lease/mutation-survivors.txt -workers 4
```

Where to start reading:

| path | layer | what it holds |
| --- | --- | --- |
| `sweepcore/` | pure core | language-agnostic `SourceFile`, `Key`, `Mutant`, `Outcome`, `Language`, and byte splicing |
| `mutants.go`, `verdict*.go`, `survivors.go` | pure core | Go AST mutator (`== != < <= > >= && ||`, `Before`/`After`, `!x`, `Equal`, `min`/`max`, `!(cond)`), `go test -json` & JUnit XML verdicts, survivor list comparison |
| `tsmut/` | pure core | TypeScript / JavaScript type-aware mutator (`=== !== == != < <= > >= && ||`, `!x`, `Math.min`/`Math.max`, `!(cond)`) |
| `pymut/` | pure core | Python mutator (`== != < <= > >= and or in not in is is not`, `not x`, `min`/`max`, `not (cond)`) |
| `sweep.go` | shell | language-agnostic orchestration: baseline, parallel workers, report |
| `stage.go` | adapter | isolated temp workspace staging (skips `.git`/caches, symlinks `node_modules`/`.venv`/`venv`) |
| `sources*.go` | adapter | non-test source file selection for Go, TS/JS, and Python |
| `runner*.go` | adapter | `GoTest` (`-overlay`), `BunTest` (`bun test`), `Pytest` (`uv run pytest` / `python -m pytest`) |
| `testrun/`, `fake/` | port / fake | run result value type and in-memory `TestRunner` fake |
