# The core / shell gate tool

The CLI checks core purity and shell decisions in Go, TypeScript, JavaScript,
Python and Rust. Use `-lang ts`, `-lang js`, `-lang python` or `-lang rust` for syntax analysis,
or the default Go mode for type-checked packages. The exact rules are in [the contract](../../references/tool-contract.md).

It is built, linted across Windows/Linux/macOS, tested, run on itself, and
mutation-swept in this repository (`just check` at the root).

Build and run:

```sh
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/core-shell-gate" .
GOOS=linux GOARCH=amd64 "$tmp/core-shell-gate" -go "$(go env GOROOT)/bin/go" \
  -module <module dir> -core ./internal/lease -shell ./internal/app \
  -decisions <module dir>/shell-decisions.txt
```

Where to start reading:

| path | layer | what it holds |
| --- | --- | --- |
| `core/core.go` | pure core | the value types: `Package`, `Packages`, `Input` |
| `core/purity.go` | pure core | the core's purity rules: import, symbol, concurrency, package var, init, input |
| `core/sites.go` | pure core | the shell's decision sites (`branch`, `switch`, `nesting`) and the two emptiness checks |
| `core/decisions.go` | pure core | the decision list: keys, `ParseDecisions`, `Compare` |
| `core/check.go` | pure core | `Check`: the `PROBLEM:` lines and the summary |
| `main.go` | shell | flags, reading the list, printing the verdict, exit codes |
| `loader.go` | port | `PackageLoader` and `DecisionListReader` |
| `golist.go` | adapter | `GoList`: `go list`, parsing, and type-checking from export data |
| `fake/` | fake | in-memory `Loader` and `DecisionLists` |
| `shell-decisions.txt` | list | the tool's own shell decisions, each with a reason |
| `core/mutation-survivors.txt` | list | the core's mutants no test can catch, each with a reason |
