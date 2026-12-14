// Package pymut is the pure Python language core for mutation-sweep:
// indentation- and f-string-aware mutation of comparison, membership, identity,
// and boolean operators, paired with JUnit verdicts for `pytest`.
package pymut

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type pyTokKind int

const (
	pyIdent pyTokKind = iota + 1
	pyLit
	pyOp
	pyFHead
	pyFMid
	pyFTail
	pyNewline
)

type pyTok struct {
	kind    pyTokKind
	text    string
	rawFrom string
	at      int
	end     int
	line    int
	col     int
	decl    string
	iterIn  bool
}

var pyMultiOps = []string{
	"**=", "//=", "<<=", ">>=", "==", "!=", "<=", ">=", ":=", "->",
	"**", "//", "<<", ">>", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "@=",
}

var pyExprStopWords = map[string]bool{
	"return": true, "if": true, "elif": true, "else": true,
	"while": true, "for": true, "def": true, "class": true,
	"import": true, "from": true, "raise": true, "yield": true,
	"assert": true, "pass": true, "break": true, "continue": true,
	"with": true, "as": true, "lambda": true, "async": true,
}

var pyExprEndPunct = map[string]bool{
	",": true, ")": true, "]": true, "}": true, ":": true, ";": true,
	"=": true, ":=": true, "->": true,
	"+=": true, "-=": true, "*=": true, "/=": true, "//=": true,
	"%=": true, "**=": true, "&=": true, "|=": true, "^=": true,
}

type pyFState struct {
	quote        byte
	triple       bool
	raw          bool
	braceDepth   int
	bracketDepth int
	// specDepth counts the fields that hold this field in their format spec:
	// 0 for a field in the string body, 1 for {w} in f"{v:{w}}".
	specDepth int
}

type pyLexer struct {
	name         string
	src          []byte
	pos          int
	line         int
	lineStart    int
	bracketDepth int
	braceDepth   int
	fstack       []pyFState
	toks         []pyTok
}

func lexPython(name string, src []byte) ([]pyTok, error) {
	l := &pyLexer{name: name, src: src, line: 1}
	for l.pos < len(l.src) {
		if err := l.step(); err != nil {
			return nil, err
		}
	}
	if len(l.fstack) > 0 {
		return nil, fmt.Errorf("parse %s:%d: unclosed f-string", name, l.line)
	}
	return l.toks, nil
}

func (l *pyLexer) step() error {
	b := l.src[l.pos]
	// Inside an f-string expression hole, top-level `:` or `}` ends the expression.
	if len(l.fstack) > 0 {
		top := l.fstack[len(l.fstack)-1]
		if l.braceDepth == top.braceDepth {
			if b == '}' {
				l.fstack = l.fstack[:len(l.fstack)-1]
				if top.specDepth > 0 {
					// a nested field closes: read on in the spec that holds it
					start, startLine, col := l.pos, l.line, l.pos-l.lineStart
					l.pos++
					top.specDepth--
					return l.scanFSpec(start, startLine, col, top)
				}
				return l.scanFStringSegment(top, false)
			}
			if b == ':' && l.bracketDepth == top.bracketDepth {
				l.fstack = l.fstack[:len(l.fstack)-1]
				return l.skipFFormatAndContinue(top)
			}
		}
	}
	switch {
	case b == ' ' || b == '\t' || b == '\r':
		l.pos++
		return nil
	case b == '\\' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n':
		l.pos += 2
		l.line++
		l.lineStart = l.pos
		return nil
	case b == '\n':
		if l.bracketDepth == 0 && len(l.fstack) == 0 {
			l.emit(pyNewline, l.pos, l.pos+1, l.line, l.pos-l.lineStart)
		}
		l.pos++
		l.line++
		l.lineStart = l.pos
		return nil
	case b == '#':
		for l.pos < len(l.src) && l.src[l.pos] != '\n' {
			l.pos++
		}
		return nil
	case b == '\'' || b == '"':
		return l.scanPyString(l.pos, false)
	case b >= '0' && b <= '9':
		l.scanNumber()
		return nil
	}
	if prefixLen, isF := l.stringPrefix(); prefixLen > 0 {
		return l.scanPyString(l.pos+prefixLen, isF)
	}
	r, width := utf8.DecodeRune(l.src[l.pos:])
	if r == '_' || unicode.IsLetter(r) {
		l.scanIdent(width)
		return nil
	}
	l.scanPunct()
	return nil
}

func (l *pyLexer) stringPrefix() (int, bool) {
	maxLen := min(2, len(l.src)-l.pos-1)
	for n := maxLen; n >= 1; n-- {
		next := l.src[l.pos+n]
		if next != '\'' && next != '"' {
			continue
		}
		p := strings.ToLower(string(l.src[l.pos : l.pos+n]))
		switch p {
		case "f", "fr", "rf":
			return n, true
		case "r", "b", "u", "br", "rb":
			return n, false
		}
	}
	return 0, false
}

func (l *pyLexer) scanPyString(quotePos int, isF bool) error {
	start, startLine, col := l.pos, l.line, l.pos-l.lineStart
	q := l.src[quotePos]
	triple := quotePos+2 < len(l.src) && l.src[quotePos+1] == q && l.src[quotePos+2] == q
	if triple {
		l.pos = quotePos + 3
	} else {
		l.pos = quotePos + 1
	}
	if isF {
		raw := bytes.ContainsAny(l.src[start:quotePos], "rR")
		st := pyFState{quote: q, triple: triple, raw: raw, braceDepth: l.braceDepth, bracketDepth: l.bracketDepth}
		return l.scanFBody(start, startLine, col, st, true)
	}
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' {
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.line++
				l.lineStart = l.pos + 2
			}
			l.pos += 2
			continue
		}
		if c == '\n' {
			if !triple {
				return fmt.Errorf("parse %s:%d: unclosed string literal", l.name, startLine)
			}
			l.line++
			l.lineStart = l.pos + 1
			l.pos++
			continue
		}
		if triple && c == q && l.pos+2 < len(l.src) && l.src[l.pos+1] == q && l.src[l.pos+2] == q {
			l.pos += 3
			l.emit(pyLit, start, l.pos, startLine, col)
			return nil
		}
		if !triple && c == q {
			l.pos++
			l.emit(pyLit, start, l.pos, startLine, col)
			return nil
		}
		l.pos++
	}
	return fmt.Errorf("parse %s:%d: unclosed string literal", l.name, startLine)
}

func (l *pyLexer) scanFStringSegment(st pyFState, isFirst bool) error {
	start, startLine, col := l.pos, l.line, l.pos-l.lineStart
	l.pos++ // skip closing }
	return l.scanFBody(start, startLine, col, st, isFirst)
}

func (l *pyLexer) skipFFormatAndContinue(st pyFState) error {
	start, startLine, col := l.pos, l.line, l.pos-l.lineStart
	l.pos++ // skip :
	return l.scanFSpec(start, startLine, col, st)
}

// scanFSpec reads the format spec of the field st up to the '}' that closes
// the field. In a spec a '{' always opens a nested field, whose expression is
// lexed as code, and a '}' always closes the field.
func (l *pyLexer) scanFSpec(start, startLine, col int, st pyFState) error {
	for l.pos < len(l.src) {
		switch l.src[l.pos] {
		case '\\':
			l.skipFEscape(st)
			continue
		case '{':
			l.pos++
			l.emit(pyFMid, start, l.pos, startLine, col)
			nested := st
			nested.specDepth++
			nested.braceDepth, nested.bracketDepth = l.braceDepth, l.bracketDepth
			l.fstack = append(l.fstack, nested)
			return nil
		case '}':
			l.pos++
			if st.specDepth == 0 {
				return l.scanFBody(start, startLine, col, st, false)
			}
			st.specDepth--
			continue
		case '\n':
			if !st.triple {
				return fmt.Errorf("parse %s:%d: unclosed f-string", l.name, startLine)
			}
			l.line++
			l.lineStart = l.pos + 1
		}
		l.pos++
	}
	return fmt.Errorf("parse %s:%d: unclosed f-string", l.name, startLine)
}

// skipFEscape moves past the backslash escape at l.pos in an f-string: the
// backslash and the byte after it or, outside a raw f-string, a whole named
// escape such as \N{less-than or equal to}, whose braces open no field. A
// brace after any other backslash still opens or closes a field, so only the
// backslash is passed.
func (l *pyLexer) skipFEscape(st pyFState) {
	rest := l.src[l.pos:]
	if !st.raw && bytes.HasPrefix(rest, []byte(`\N{`)) {
		if _, after, found := bytes.Cut(rest, []byte("}")); found {
			l.pos = len(l.src) - len(after)
			return
		}
	}
	if bytes.HasPrefix(rest, []byte(`\{`)) || bytes.HasPrefix(rest, []byte(`\}`)) {
		l.pos++
		return
	}
	if l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
		l.line++
		l.lineStart = l.pos + 2
	}
	l.pos += 2
}

func (l *pyLexer) scanFBody(start, startLine, col int, st pyFState, isFirst bool) error {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' {
			l.skipFEscape(st)
			continue
		}
		if c == '\n' {
			if !st.triple {
				return fmt.Errorf("parse %s:%d: unclosed f-string", l.name, startLine)
			}
			l.line++
			l.lineStart = l.pos + 1
			l.pos++
			continue
		}
		if c == '{' {
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '{' {
				l.pos += 2
				continue
			}
			l.pos++
			kind := pyFMid
			if isFirst {
				kind = pyFHead
			}
			l.emit(kind, start, l.pos, startLine, col)
			st.braceDepth = l.braceDepth
			st.bracketDepth = l.bracketDepth
			l.fstack = append(l.fstack, st)
			return nil
		}
		if c == '}' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '}' {
			l.pos += 2
			continue
		}
		if st.triple && c == st.quote && l.pos+2 < len(l.src) && l.src[l.pos+1] == st.quote && l.src[l.pos+2] == st.quote {
			l.pos += 3
			kind := pyFTail
			if isFirst {
				kind = pyLit
			}
			l.emit(kind, start, l.pos, startLine, col)
			return nil
		}
		if !st.triple && c == st.quote {
			l.pos++
			kind := pyFTail
			if isFirst {
				kind = pyLit
			}
			l.emit(kind, start, l.pos, startLine, col)
			return nil
		}
		l.pos++
	}
	return fmt.Errorf("parse %s:%d: unclosed f-string", l.name, startLine)
}

func (l *pyLexer) scanNumber() {
	start, line, col := l.pos, l.line, l.pos-l.lineStart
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
	l.emit(pyLit, start, l.pos, line, col)
}

func (l *pyLexer) scanIdent(firstWidth int) {
	start, line, col := l.pos, l.line, l.pos-l.lineStart
	l.pos += firstWidth
	for l.pos < len(l.src) {
		r, w := utf8.DecodeRune(l.src[l.pos:])
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			break
		}
		l.pos += w
	}
	l.emit(pyIdent, start, l.pos, line, col)
}

func (l *pyLexer) scanPunct() {
	start, line, col := l.pos, l.line, l.pos-l.lineStart
	rem := string(l.src[l.pos:])
	for _, op := range pyMultiOps {
		if strings.HasPrefix(rem, op) {
			l.pos += len(op)
			l.emit(pyOp, start, l.pos, line, col)
			return
		}
	}
	ch := l.src[l.pos]
	switch ch {
	case '(', '[':
		l.bracketDepth++
	case ')', ']':
		if l.bracketDepth > 0 {
			l.bracketDepth--
		}
	case '{':
		l.bracketDepth++
		l.braceDepth++
	case '}':
		if l.bracketDepth > 0 {
			l.bracketDepth--
		}
		if l.braceDepth > 0 {
			l.braceDepth--
		}
	}
	l.pos++
	l.emit(pyOp, start, l.pos, line, col)
}

func (l *pyLexer) emit(kind pyTokKind, start, end, line, col int) {
	txt := string(l.src[start:end])
	l.toks = append(l.toks, pyTok{
		kind:    kind,
		text:    txt,
		rawFrom: txt,
		at:      start,
		end:     end,
		line:    line,
		col:     col,
	})
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
