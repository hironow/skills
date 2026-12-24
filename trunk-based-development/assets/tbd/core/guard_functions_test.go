package core

import "testing"

func TestDecideGuardJudgesAFunctionWhereItIsCalled(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`mkfile() { echo x > "$1"; }; mkfile /tmp/a; mkfile docs/b; ls .githooks`, DecisionAllow},
		{`f() { rm "$1"; }; ls .githooks`, DecisionAllow},
		{`f() { D=$1; rm "$D/a"; }; f docs; ls .githooks`, DecisionAllow},
		{`f() { cd "$1" && rm a; }; f docs; rm b; ls .githooks`, DecisionAllow},
		{`f() { local x=$1; for y in "$@"; do rm "$y"; done; }; f a b; ls .githooks`, DecisionAllow},
		{`run() { "$@"; }; run rm a; ls .githooks`, DecisionAllow},
		{`judge() { out=$("$@" b < "$S/a"); }; judge ./x; ls .githooks`, DecisionAllow},
		{`f() { for y; do rm "$y"; done; }; f a b; ls .githooks`, DecisionAllow},
		{`f() { while [ $# -gt 0 ]; do rm "$1"; shift; done; }; f a b; ls .githooks`, DecisionAllow},
		{`f() { rm "${1:-docs}"; }; f a; f; ls .githooks`, DecisionAllow},
		{`set -- a b; rm "$1" "$2"; ls .githooks`, DecisionAllow},
		{`f() { g "$1"; }; g() { rm "$1"; }; f a; ls .githooks`, DecisionAllow},
		{`f() { rm "$1"; }; g() { f "$1"; }; for x in a b; do g "$x"; done; ls .githooks`, DecisionAllow},
		{`bash -c 'f() { echo x > "$1"; }; f a'; ls .githooks`, DecisionAllow},
		{`f() { rm "$1"; }; if f a; then ls .githooks; fi`, DecisionAllow},

		{`f() { rm "$1"; }; f "$x"; ls .githooks`, DecisionAsk},
		{`f() { rm "$x"; }; f a; ls .githooks`, DecisionAsk},
		{`f() { rm "${1:-$x}"; }; f; ls .githooks`, DecisionAsk},
		{`f() { set -- "$x"; rm "$1"; }; f a; ls .githooks`, DecisionAsk},
		{`f() { for y; do rm "$y"; done; }; f a "$x"; ls .githooks`, DecisionAsk},
		{`f() { [ -d "$1a" ] && f "$1a"; rm "$1"; }; f x; ls .githooks`, DecisionAsk},
		{`set -- a; (set -- "$x"; rm "$1"); ls .githooks`, DecisionAsk},
		{`set -- "$x"; rm "$1"; ls .githooks`, DecisionAsk},
		{`set -- a; [ -d a ] && set -- "$x"; rm "$1"; ls .githooks`, DecisionAsk},
		{`f() { rm "$1/pre-push"; }; set -- .githooks; f "$@"`, DecisionAsk},
		{`bash -c 'f() { rm "$1"; ./x.sh; }; f a'; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; f a b; f "$(cat c)"; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; "$c" a; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; g() { "$c" a; }; g; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; eval "$c"; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; . ./x.sh; ls .githooks`, DecisionAsk},
		{`. ./x.sh; f() { rm "$1"; }; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; export -f f; parallel f < list; ls .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; declare -fx f; ./x.sh; ls .githooks`, DecisionAsk},
		{`set -a; f() { rm "$1"; }; ./x.sh; ls .githooks`, DecisionAsk},
		{`set -o allexport; f() { rm "$1"; }; ./x.sh; ls .githooks`, DecisionAsk},
		{`f() { rm "$2"; }; mapfile -c 1 -C f < list; ls .githooks`, DecisionAsk},
		{`command_not_found_handle() { rm "$1"; }; ls .githooks`, DecisionAsk},
		{`TRAPDEBUG() { rm "$x"; }; ls .githooks`, DecisionAsk},
		{`chpwd() { rm "$x"; }; ls .githooks`, DecisionAsk},
		{`f() { cd "$1"; }; f "$x"; rm b; ls .githooks`, DecisionAsk},
		{`f() { read D; }; f; rm "$D"; ls .githooks`, DecisionAsk},
		{`while :; do f .githooks; f() { rm "$1/pre-push"; }; done`, DecisionAsk},
		{`() { rm "$1/pre-push"; } .githooks`, DecisionAsk},
		{`f() { rm "$1"; }; true || g() { f() { :; }; }; g; f .githooks/pre-push`, DecisionAsk},
		{`f() { rm "$1"; } || g() { f() { :; }; }; g || f .githooks/pre-push`, DecisionAsk},
	})
}

func TestDecideGuardKnowsThatAPatternCanBeSeveralArguments(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`f() { rm "$2"; }; f .g*/*`, DecisionAsk},
		{`f() { rm "$3"; }; f a .g*/*`, DecisionAsk},
		{`f() { shift; rm "$@"; }; f .g*/*`, DecisionAsk},
		{`f() { shift 2; rm "$1"; }; f docs/* .githooks/pre-push a`, DecisionAsk},
		{`f() { shift; shift; rm "$1"; }; f a .g*/*`, DecisionAsk},
		{`f() { local a=$2; rm "$a"; }; f .g*/*`, DecisionAsk},
		{`f() { rm "$4"; }; f docs/* .githooks/pre-push`, DecisionAsk},
		{`f() { g "$2"; }; g() { rm "$1"; }; f .g*/*`, DecisionAsk},
		{`set -- .g*/*; shift; rm "$@"`, DecisionAsk},
		{`set -- $(printf '%s\n' .g*/*); shift; rm "$@"`, DecisionAsk},
		{`set -- .g*/*; rm "${@:2}"`, DecisionAsk},
		{`set -- .g*/*; rm "${@:2:1}"`, DecisionAsk},
		{`set -- a .g*/*; rm "${@:3}"`, DecisionAsk},
		{`set -- a .g*/*; rm "${@: -2:1}"`, DecisionAsk},
		{`shopt -s nullglob; f() { rm "$1"; }; f none* .githooks/x`, DecisionAsk},
		{`set -- a .githooks/x; rm "${!#}"`, DecisionAsk},
		{`f() { rm "${!#}"; }; f a b .githooks/x`, DecisionAsk},
		{`f() { rm "${!#}"; }; f a .g*/*`, DecisionAsk},
		{`f() { cat "$1"; rm "${!#}"; }; f .githooks/pre-push docs/a`, DecisionAllow},

		{`f() { rm "$1"; }; f a .githooks/*`, DecisionAllow},
		{`f() { cat "$1"; rm "$2"; }; f .githooks/pre-push docs/*`, DecisionAllow},
		{`f() { cat "$1"; shift; rm "$@"; }; f .githooks/pre-push docs/*`, DecisionAllow},
		{`f() { cat "$1"; rm "${@:2}"; }; f .githooks/pre-push docs/*`, DecisionAllow},
		{`f() { cat "$1"; rm "${@:2:1}"; }; f .githooks/pre-push a docs/*`, DecisionAllow},
		{`f() { rm "$1"; }; f docs/* .githooks/pre-push`, DecisionAllow},
		{`f() { rm "${@:$n}"; }; f a docs/b; ls .githooks`, DecisionAsk},
		{`f() { rm "${@:n}"; }; f a docs/b; ls .githooks`, DecisionAsk},
		{`f() { rm "${1#a}"; }; f a docs/b; ls .githooks`, DecisionAsk},
		{`f() { rm "${@:2}"; }; f a "$x"; ls .githooks`, DecisionAsk},
	})
}

func TestDecideGuardSeesEachCallOfAFunction(t *testing.T) {
	for _, call := range []string{
		`f .githooks`, `! f .githooks`, `time f .githooks`, `f .githooks &`, `coproc f .githooks`, `{ f .githooks; } 2>&1`, `(f .githooks)`,
		`if f .githooks; then :; fi`, `if a; then :; elif f .githooks; then :; fi`, `while f .githooks; do :; done`, `until f .githooks; do :; done`,
		`x=$(f .githooks)`, "x=`f .githooks`", `echo "$(f .githooks)"`, `[[ -n $(f .githooks) ]]`, `[ -n "$(f .githooks)" ]`, `(( $(f .githooks) ))`,
		`case $(f .githooks) in a) ;; esac`, `case a in $(f .githooks)) ;; esac`, `case a in a) f .githooks;; esac`, `a=(b $(f .githooks))`, `a[$(f .githooks)]=1`,
		`echo > "$(f .githooks)"`, `cat <<< "$(f .githooks)"`, "cat <<E\n$(f .githooks)\nE", `echo "${x:-$(f .githooks)}"`, `echo "${x/$(f .githooks)/a}"`,
		`cat <(f .githooks)`, `echo a > >(f .githooks)`, `for x in $(f .githooks); do :; done`, `for x in .githooks; do f "$x"; done`,
		`for ((i=$(f .githooks);;)); do :; done`, `select x in $(f .githooks); do :; done`, `let "x=$(f .githooks)"`, `declare x=$(f .githooks)`, `x=1 f .githooks`,
		`trap 'f .githooks' EXIT`, `trap "f .githooks" 0; exit`, `eval 'f .githooks'`, `eval f .githooks`, `alias g='f .githooks'; g`, `c=f; $c .githooks`,
		`c='f .githooks'; $c`, `g() { f "$1"; }; g .githooks`, `g() { "$@"; }; g f .githooks`, `g() { shift; f "$@"; }; g a .githooks`, `set -- .githooks; f "$1"`,
		`a=(f .githooks); "${a[@]}"`, `true && f .githooks`, `false || f .githooks`, `a | f .githooks`, `f .githooks | a`, `a | while read x; do f .githooks; done`,
		`export -f f; bash -c 'f .githooks'`, `export -f f; echo a | xargs -I{} bash -c 'f .githooks'`, `export -f f; find . -exec bash -c 'f .githooks' \;`,
		`export -f f; echo .githooks | xargs -I{} bash -c 'f {}'`, `f() { rm "$1/commit-msg"; }; f .githooks`, `x=.githooks; f $x`, `f .git*`, `f .git{hooks,x}`,
		`g() { f .githooks; }; trap g EXIT`, `exec 3< <(f .githooks)`, `printf '%s' "$(f .githooks)"`,
	} {
		script := "f() { rm \"$1/pre-push\"; }\n" + call
		checkGuardCases(t, []guardCase{{script, DecisionAsk}})
	}
}

func TestDecideGuardKnowsThatAProgramCanChangeTheOrderOfItsOutput(t *testing.T) {
	checkGuardCases(t, []guardCase{
		{`set -- $(echo a .githooks/pre-push | awk '{print $2}'); rm "$1"`, DecisionAsk},
		{`set -- b; set -- $(echo a .githooks/pre-push | awk '{print $2}'); rm "$1"`, DecisionAsk},
		{`set -- a $(echo a .githooks/pre-push | cut -d' ' -f2); rm "$2"`, DecisionAsk},
		{`x=$(echo a .githooks/pre-push | awk '{print $2}'); set -- $x; rm "$1"`, DecisionAsk},
		{`f() { rm "$1"; }; f $(echo a .githooks/pre-push | awk '{print $2}')`, DecisionAsk},
		{`bash -c 'rm "$1"' _ $(echo a .githooks/pre-push | awk '{print $2}')`, DecisionAsk},

		{`set -- $(echo a .githooks/pre-push); rm "$1"`, DecisionAllow},
		{`set -- $(echo a b | awk '{print $2}') .githooks/pre-push; cat "$2"`, DecisionAllow},
		{`f() { rm "$1"; }; f a; cat .githooks/pre-push`, DecisionAllow},
		{`f() { cat "$1"; }; f $(echo a .githooks/pre-push | awk '{print $2}')`, DecisionAllow},
	})
}
