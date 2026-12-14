// Package tsmut is the pure TypeScript and JavaScript language core for
// mutation-sweep: lexical/type-aware mutation of comparison and logical
// operators, paired with JUnit verdicts for `bun test`.
package tsmut

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tsTokKind int

const (
	tsIdent tsTokKind = iota + 1
	tsLit
	tsOp
	tsTplHead
	tsTplMid
	tsTplTail
)

type tsTok struct {
	kind   tsTokKind
	text   string
	at     int
	end    int
	line   int
	isType bool
	decl   string
	// prefixNot marks a ! that negates the expression after it, not the
	// non-null assertion or definite assignment after an expression.
	prefixNot bool
	// raw is the token's index in the list that still holds the type tokens.
	raw int
}

var tsPrefixKeywords = map[string]bool{
	"return": true, "throw": true, "case": true, "typeof": true,
	"void": true, "delete": true, "in": true, "instanceof": true,
	"yield": true, "await": true, "of": true, "new": true,
	"else": true, "do": true, "export": true, "default": true,
}

var tsMultiOps = []string{
	">>>=", "===", "!==", ">>=", "<<=", ">>>", "**=", "&&=", "||=", "??=", "...",
	"=>", "==", "!=", "<=", ">=", "&&", "||", "??", "<<", ">>", "**", "++", "--",
	"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=",
}

type tsLexer struct {
	name          string
	src           []byte
	pos           int
	line          int
	canFollowExpr bool
	braceDepth    int
	tplBraces     []int
	// headers holds, for each open parenthesis, whether it opens the head of
	// an if, while, for, or with statement: after its closing parenthesis a
	// statement starts, so a slash there begins a regex, not a division.
	headers []bool
	toks    []tsTok
	// lastLine is the line the last token ends on.
	lastLine int
}

var tsStatementHeadKeywords = map[string]bool{"if": true, "while": true, "for": true, "with": true}

func lexTS(name string, src []byte) ([]tsTok, error) {
	l := &tsLexer{name: name, src: src, line: 1}
	if len(src) >= 2 && src[0] == '#' && src[1] == '!' {
		for l.pos < len(l.src) && l.src[l.pos] != '\n' {
			l.pos++
		}
	}
	for l.pos < len(l.src) {
		if err := l.step(); err != nil {
			return nil, err
		}
	}
	if len(l.tplBraces) > 0 {
		return nil, fmt.Errorf("parse %s:%d: unclosed template literal", name, l.line)
	}
	return l.toks, nil
}

func (l *tsLexer) step() error {
	b := l.src[l.pos]
	switch {
	case b == ' ' || b == '\t' || b == '\r':
		l.pos++
		return nil
	case b == '\n':
		l.pos++
		l.line++
		return nil
	case b == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/':
		l.pos += 2
		for l.pos < len(l.src) && l.src[l.pos] != '\n' {
			l.pos++
		}
		return nil
	case b == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '*':
		return l.skipBlockComment()
	case b == '\'' || b == '"':
		return l.scanQuote(b)
	case b == '`':
		return l.scanTemplate(true)
	case b == '}' && len(l.tplBraces) > 0 && l.braceDepth == l.tplBraces[len(l.tplBraces)-1]:
		l.tplBraces = l.tplBraces[:len(l.tplBraces)-1]
		return l.scanTemplate(false)
	case b == '/' && !l.canFollowExpr:
		return l.scanRegex()
	case (b >= '0' && b <= '9') || (b == '.' && l.pos+1 < len(l.src) && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9'):
		l.scanNumber()
		return nil
	}
	r, width := utf8.DecodeRune(l.src[l.pos:])
	if isTSIdentStart(r) {
		l.scanIdent(width)
		return nil
	}
	l.scanPunct()
	return nil
}

func (l *tsLexer) skipBlockComment() error {
	startLine := l.line
	l.pos += 2
	for l.pos+1 < len(l.src) {
		if l.src[l.pos] == '\n' {
			l.line++
		}
		if l.src[l.pos] == '*' && l.src[l.pos+1] == '/' {
			l.pos += 2
			return nil
		}
		l.pos++
	}
	return fmt.Errorf("parse %s:%d: unclosed block comment", l.name, startLine)
}

func (l *tsLexer) scanQuote(quote byte) error {
	start, startLine := l.pos, l.line
	l.pos++
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' {
			l.pos += 2
			continue
		}
		if c == '\n' {
			return fmt.Errorf("parse %s:%d: unclosed string literal", l.name, startLine)
		}
		l.pos++
		if c == quote {
			l.emit(tsLit, start, l.pos, startLine)
			l.canFollowExpr = true
			return nil
		}
	}
	return fmt.Errorf("parse %s:%d: unclosed string literal", l.name, startLine)
}

func (l *tsLexer) scanTemplate(fromBacktick bool) error {
	start, startLine := l.pos, l.line
	l.pos++ // skip ` or }
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' {
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.line++
			}
			l.pos += 2
			continue
		}
		if c == '\n' {
			l.line++
			l.pos++
			continue
		}
		if c == '$' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
			l.pos += 2
			kind := tsTplMid
			if fromBacktick {
				kind = tsTplHead
			}
			l.emit(kind, start, l.pos, startLine)
			l.tplBraces = append(l.tplBraces, l.braceDepth)
			l.canFollowExpr = false
			return nil
		}
		if c == '`' {
			l.pos++
			kind := tsTplTail
			if fromBacktick {
				kind = tsLit
			}
			l.emit(kind, start, l.pos, startLine)
			l.canFollowExpr = true
			return nil
		}
		l.pos++
	}
	return fmt.Errorf("parse %s:%d: unclosed template literal", l.name, startLine)
}

func (l *tsLexer) scanRegex() error {
	start, startLine := l.pos, l.line
	l.pos++ // skip /
	inClass := false
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' {
			l.pos += 2
			continue
		}
		if c == '\n' {
			return fmt.Errorf("parse %s:%d: unclosed regex literal", l.name, startLine)
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			l.pos++
			for l.pos < len(l.src) && isASCIIAlpha(l.src[l.pos]) {
				l.pos++
			}
			l.emit(tsLit, start, l.pos, startLine)
			l.canFollowExpr = true
			return nil
		}
		l.pos++
	}
	return fmt.Errorf("parse %s:%d: unclosed regex literal", l.name, startLine)
}

func (l *tsLexer) scanNumber() {
	start, line := l.pos, l.line
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if (c >= '0' && c <= '9') || isASCIIAlpha(c) || c == '_' || c == '.' {
			l.pos++
			continue
		}
		if (c == '+' || c == '-') && l.pos > start && (l.src[l.pos-1] == 'e' || l.src[l.pos-1] == 'E') {
			l.pos++
			continue
		}
		break
	}
	l.emit(tsLit, start, l.pos, line)
	l.canFollowExpr = true
}

func (l *tsLexer) scanIdent(firstWidth int) {
	start, line := l.pos, l.line
	l.pos += firstWidth
	for l.pos < len(l.src) {
		r, w := utf8.DecodeRune(l.src[l.pos:])
		if !isTSIdentPart(r) {
			break
		}
		l.pos += w
	}
	afterDot := len(l.toks) > 0 && (l.toks[len(l.toks)-1].text == "." || l.toks[len(l.toks)-1].text == "?.")
	l.emit(tsIdent, start, l.pos, line)
	// A keyword after a dot is a property name, as in mod.default / 2.
	l.canFollowExpr = afterDot || !tsPrefixKeywords[string(l.src[start:l.pos])]
}

func (l *tsLexer) scanPunct() {
	start, line := l.pos, l.line
	rem := string(l.src[l.pos:])
	if strings.HasPrefix(rem, "?.") && (len(rem) < 3 || rem[2] < '0' || rem[2] > '9') {
		l.pos += 2
		l.emit(tsOp, start, l.pos, line)
		l.canFollowExpr = false
		return
	}
	for _, op := range tsMultiOps {
		if strings.HasPrefix(rem, op) {
			l.pos += len(op)
			l.emit(tsOp, start, l.pos, line)
			l.canFollowExpr = op == "++" || op == "--"
			return
		}
	}
	ch := l.src[l.pos]
	closesHeader := false
	switch ch {
	case '{':
		l.braceDepth++
	case '}':
		if l.braceDepth > 0 {
			l.braceDepth--
		}
	case '(':
		l.headers = append(l.headers, l.opensStatementHead())
	case ')':
		if n := len(l.headers); n > 0 {
			closesHeader = l.headers[n-1]
			l.headers = l.headers[:n-1]
		}
	}
	// TypeScript reads a ! after a line break as a prefix, never as a
	// non-null assertion.
	prefixNot := ch == '!' && (!l.canFollowExpr || line > l.lastLine)
	l.pos++
	l.emit(tsOp, start, l.pos, line)
	l.toks[len(l.toks)-1].prefixNot = prefixNot
	l.canFollowExpr = (ch == ')' && !closesHeader) || ch == ']' || (ch == '!' && !prefixNot)
}

// opensStatementHead reports whether the parenthesis about to be emitted opens
// the head of an if, while, for (or for await), or with statement. A keyword
// after a dot is a property name, as in obj.with(x).
func (l *tsLexer) opensStatementHead() bool {
	i := len(l.toks) - 1
	if i >= 1 && l.toks[i].kind == tsIdent && l.toks[i].text == "await" && l.toks[i-1].text == "for" {
		i--
	}
	if i < 0 || l.toks[i].kind != tsIdent || !tsStatementHeadKeywords[l.toks[i].text] {
		return false
	}
	return i == 0 || (l.toks[i-1].text != "." && l.toks[i-1].text != "?.")
}

func (l *tsLexer) emit(kind tsTokKind, start, end, line int) {
	l.toks = append(l.toks, tsTok{
		kind: kind,
		text: string(l.src[start:end]),
		at:   start,
		end:  end,
		line: line,
	})
	l.lastLine = l.line
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isTSIdentStart(r rune) bool {
	return r == '$' || r == '_' || unicode.IsLetter(r)
}

func isTSIdentPart(r rune) bool {
	return isTSIdentStart(r) || unicode.IsDigit(r)
}
