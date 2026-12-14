
# judge ./lease's tests by a mutation sweep (tools/mutation-sweep)
mutation-sweep:
    #!/usr/bin/env bash
    set -euo pipefail
    tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
    go build -C tools/mutation-sweep -o "$tmp/mutation-sweep" .
    "$tmp/mutation-sweep" -go "$(go env GOROOT)/bin/go" -module . -package ./lease \
        -survivors lease/mutation-survivors.txt -workers 4 -scrub-env DEPOT_
