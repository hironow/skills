package sourcegate

import (
	"strconv"
	"strings"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

func (a inspection) sqlLiteral(n syntax, decl string) {
	switch n.kind() {
	case "string", "string_literal", "raw_string_literal", "template_string":
	default:
		return
	}
	text := n.text()
	i := strings.IndexAny(text, "'\"`")
	if i < 0 {
		return
	}
	prefix := strings.ToLower(text[:i])
	raw := prefix == "r" || n.kind() == "raw_string_literal" && strings.TrimRight(prefix, "#") == "r"
	if prefix != "" && prefix != "u" && !raw {
		return
	}
	for c := 0; c < n.NamedChildCount(); c++ {
		switch n.child(c).kind() {
		case "interpolation", "template_substitution":
			return
		}
	}
	delim := text[i : i+1]
	if strings.HasPrefix(text[i:], strings.Repeat(delim, 3)) {
		delim = strings.Repeat(delim, 3)
	}
	suffix := delim
	if n.kind() == "raw_string_literal" {
		suffix += strings.TrimPrefix(prefix, "r")
	}
	body, ok := strings.CutSuffix(text[i+len(delim):], suffix)
	if !ok {
		return
	}
	if !raw && strings.Contains(body, `\`) {
		var decoded strings.Builder
		for {
			head, rest, found := strings.Cut(body, `\`)
			decoded.WriteString(head)
			if !found {
				break
			}
			r, _, tail, err := strconv.UnquoteChar(`\`+rest, delim[0])
			if err != nil {
				return
			}
			decoded.WriteRune(r)
			body = tail
		}
		body = decoded.String()
	}
	if a.sql.HasDecision(body) {
		a.site(n, decl, core.KindSQL)
	}
}
