package core

import (
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"
)

// SQLMatcher tokenizes static query text across all frontends.
type SQLMatcher struct{ token *regexp.Regexp }

func NewSQLMatcher() SQLMatcher {
	const comments = `--[^\r\n]*|/\*`
	const quoted = `'(?:''|[^'])*(?:'|$)|"(?:""|[^"])*(?:"|$)|\[(?:\]\]|[^\]])*(?:\]|$)` + "|`(?:``|[^`])*(?:`|$)"
	const words = `\$(?:[a-z_][a-z_0-9]*)?\$|[a-z_0-9$]+`
	return SQLMatcher{regexp.MustCompile(`(?is)^(?:[[:space:]]+|` + comments + "|" + quoted + "|" + words + `|<>|!=|<=|>=|.)`)}
}

// HasDecision reports one finding per statement-shaped query literal.
func (m SQLMatcher) HasDecision(query string) bool {
	where := []bool{false}
	var first, previous, before string
	for query != "" {
		raw := m.token.FindString(query)
		query = query[len(raw):]
		if raw == "/*" {
			query = afterSQLComment(query)
			continue
		}
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(raw, "--") {
			continue
		}
		word := strings.ToUpper(raw)
		if tag, prefixed := strings.CutPrefix(raw, "$"); prefixed && strings.HasSuffix(tag, "$") {
			_, rest, closed := strings.Cut(query, raw)
			if !closed {
				return false
			}
			query, word = rest, "?"
		}
		if first == "" {
			switch word {
			case "SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "MERGE", "REPLACE":
				first = word
			default:
				return false
			}
		}
		top := len(where) - 1
		switch word {
		case "CURRENT_TIMESTAMP":
			return true
		case "WHEN":
			if previous == "CASE" {
				return true
			}
		case "(":
			where = append(where, where[top])
		case ")":
			if previous == "(" && before == "NOW" {
				return true
			}
			if top == 0 {
				return false
			}
			where = where[:top]
		case "WHERE":
			where[top] = true
		case "SELECT", "GROUP", "HAVING", "ORDER", "LIMIT", "OFFSET", "UNION", "INTERSECT", "EXCEPT", "RETURNING", "WINDOW", "FETCH":
			where[top] = false
		case "=", "<", ">", "<=", ">=", "<>", "!=":
			if where[top] {
				return true
			}
		case ";":
			first = ""
			where = []bool{false}
		}
		before, previous = previous, word
	}
	return false
}

func afterSQLComment(text string) string {
	for depth := 1; depth > 0; {
		i := strings.IndexAny(text, "*/")
		if i < 0 {
			return ""
		}
		text = text[i:]
		switch {
		case strings.HasPrefix(text, "/*"):
			depth++
			text = text[2:]
		case strings.HasPrefix(text, "*/"):
			depth--
			text = text[2:]
		default:
			text = text[1:]
		}
	}
	return text
}

func (f *finder) sqlLiterals(n ast.Node, matcher SQLMatcher) {
	ast.Inspect(n, func(n ast.Node) bool {
		var expr ast.Expr
		switch x := n.(type) {
		case *ast.BasicLit:
			if x.Kind != token.STRING {
				return true
			}
			expr = x
		case *ast.BinaryExpr:
			if x.Op != token.ADD {
				return true
			}
			expr = x
		default:
			return true
		}
		v := f.info.Types[expr].Value
		if v == nil {
			return true
		}
		query, err := strconv.Unquote(v.ExactString())
		if err != nil {
			return true
		}
		if matcher.HasDecision(query) {
			f.add(expr.Pos(), exprText(expr), KindSQL)
		}
		return false
	})
}
