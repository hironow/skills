package tsmut

import "strings"

func skipTSAsType(toks []tsTok, i int) int {
	angle, paren, brack, brace := 0, 0, 0, 0
	for ; i < len(toks); i++ {
		txt := toks[i].text
		if angle == 0 && paren == 0 && brack == 0 && brace == 0 {
			switch txt {
			case ";", ",", ")", "]", "}", "?", ":", "&&", "||", "??", "===", "!==", "==", "!=", "<=", ">=", "=":
				return i
			case "<", ">":
				if i > 0 && (toks[i-1].kind == tsIdent || toks[i-1].text == "]" || toks[i-1].text == "}") && txt == "<" {
					angle++
					continue
				}
				return i
			}
			if toks[i].kind == tsIdent && (txt == "satisfies" || txt == "as") {
				return i
			}
		}
		switch txt {
		case "<":
			angle++
		case ">":
			if angle > 0 {
				angle--
			}
		case ">>":
			angle = max(0, angle-2)
		case "(":
			paren++
		case ")":
			paren--
		case "[":
			brack++
		case "]":
			brack--
		case "{":
			brace++
		case "}":
			brace--
		}
	}
	return len(toks)
}

func isTSParamListStart(toks []tsTok, openParen int) bool {
	if openParen > 0 {
		prev := toks[openParen-1]
		if prev.text == "function" || (prev.text == ">" && prev.isType) {
			return true
		}
		if prev.kind == tsIdent && openParen >= 2 && toks[openParen-2].text == "function" {
			return true
		}
	}
	// Look ahead past matching `)` for `=>` or `: Type =>` or `{` (method)
	closeParen := findMatchingParen(toks, openParen)
	if closeParen < 0 || closeParen+1 >= len(toks) {
		return false
	}
	next := toks[closeParen+1].text
	if next == "=>" || next == ":" {
		return true
	}
	if next == "{" && openParen > 0 && toks[openParen-1].kind == tsIdent {
		kw := toks[openParen-1].text
		return kw != "if" && kw != "for" && kw != "while" && kw != "switch" && kw != "catch"
	}
	return false
}

func findMatchingParen(toks []tsTok, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(toks); i++ {
		switch toks[i].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

var tsNonGenericTokens = map[string]bool{
	"&&": true, "||": true,
	"===": true, "!==": true, "==": true, "!=": true, "<=": true, ">=": true,
	"+": true, "*": true, "/": true, "%": true, "++": true, "--": true,
	"if": true, "else": true, "return": true, "for": true, "while": true,
	"do": true, "switch": true, "case": true, "throw": true,
	"const": true, "let": true, "var": true,
}

// tsTypeWords are the names that stand before a ( or a { of a type. After any other name, ( is a call and { a body.
var tsTypeWords = map[string]bool{
	"as": true, "extends": true, "import": true, "in": true, "is": true, "keyof": true, "new": true, "readonly": true,
}

// tsUnnamedGenerics can stand between an = and the type parameters of the value.
var tsUnnamedGenerics = map[string]bool{"async": true, "class": true, "function": true}

var tsOpening = map[string]string{")": "(", "]": "[", "}": "{"}

// tsTypeLevel is a bracket that is open in a type argument list, with what a : ; or ? in it needs to belong to a type.
type tsTypeLevel struct {
	open      string
	before    tsTok // the token before the bracket
	annotated bool  // the member of an object type has its :
	mapped    bool  // the key of a mapped type has its in
	extends   bool  // a conditional type waits for its ?
	branches  int   // conditional types that wait for their :
}

// matchTSAngleGroup reports whether toks[i] ("<") opens a TypeScript generic
// parameter list or generic call/type argument list `<...>`, returning the
// index just past the closing ">". Between two comparisons, `a < b, c > (d)`,
// anything can stand that an argument list can hold, so what is no type ends the search.
func matchTSAngleGroup(toks []tsTok, i int) (int, bool) {
	canBeGeneric := i == 0
	if i > 0 {
		prev := toks[i-1]
		canBeGeneric = prev.kind == tsIdent || prev.text == ")" || prev.text == "]" || prev.text == "=" || prev.text == ":"
	}
	if !canBeGeneric {
		return 0, false
	}
	levels := []tsTypeLevel{{open: "<"}}
	prev := toks[i]
	for j := i + 1; j < len(toks); j++ {
		txt, top := toks[j].text, &levels[len(levels)-1]
		before := prev
		prev = toks[j]
		if tsNonGenericTokens[txt] {
			return 0, false
		}
		switch txt {
		case "<", "[":
			levels = append(levels, tsTypeLevel{open: txt, before: before})
		case "(", "{":
			if opensNoTSType(before, txt, top.open) {
				return 0, false
			}
			levels = append(levels, tsTypeLevel{open: txt, before: before})
		case ")", "]", "}":
			if top.open != tsOpening[txt] {
				return 0, false
			}
			levels = levels[:len(levels)-1]
		case ">", ">>", ">>>":
			for range txt {
				if len(levels) == 0 || levels[len(levels)-1].open != "<" {
					return 0, false
				}
				prev = levels[len(levels)-1].before // g<T>( is a call as g( is
				levels = levels[:len(levels)-1]
			}
			if len(levels) == 0 {
				return checkAfterTSAngle(toks, i, j+1)
			}
		case "=":
			// The default of a type parameter. In const t = a < b, u = 1 it is the next variable.
			if top.open != "<" || (i > 1 && toks[i-2].text == "=" && !tsUnnamedGenerics[toks[i-1].text]) {
				return 0, false
			}
		default:
			if j+1 == len(toks) || !top.take(before.text, txt, toks[j+1].text) {
				return 0, false
			}
		}
	}
	return 0, false
}

// opensNoTSType reports whether the bracket after prev is a call or a body. In an object type, name( is a method.
func opensNoTSType(prev tsTok, bracket, inside string) bool {
	if bracket == "(" && inside == "{" {
		return false
	}
	return (prev.kind == tsIdent && !tsTypeWords[prev.text]) || prev.text == ")" || prev.text == "]"
}

// take reads a token between prev and next, and reports whether it can belong to a type.
func (l *tsTypeLevel) take(prev, txt, next string) bool {
	switch txt {
	case "extends":
		l.extends = prev != "." && next != ":"
	case "in":
		l.mapped = l.open == "["
	case "as":
		return l.mapped || next == ":" // [K in T as X], or a member of this name
	case "?":
		if next == ":" || next == "," || next == ")" || next == "]" {
			return true // optional: the ? of an expression has its value next
		}
		if !l.extends {
			return false
		}
		l.extends = false
		l.branches++
	case ":":
		if l.branches > 0 {
			l.branches--
			return true
		}
		l.annotated = true
		return l.open != "<"
	case ";":
		ok := l.open == "{" && l.annotated
		l.annotated, l.extends = false, false
		return ok
	case ",":
		l.extends = false
	}
	return true
}

func checkAfterTSAngle(toks []tsTok, start, after int) (int, bool) {
	if after >= len(toks) {
		return 0, false
	}
	next := toks[after]
	// `function f<T>(...)`, `parse<T>(...)`, `class C<T> {`, `class C<T> extends ...`, ``tag<T>`...` ``
	if next.text == "(" || next.text == "{" || next.kind == tsTplHead || strings.HasPrefix(next.text, "`") {
		return after, true
	}
	if next.kind == tsIdent && (next.text == "extends" || next.text == "implements") {
		return after, true
	}
	// Inside `extends Foo<T>` or `implements Bar<T>` before `{`
	if start >= 2 && toks[start-2].kind == tsIdent && (toks[start-2].text == "extends" || toks[start-2].text == "implements") {
		return after, true
	}
	return 0, false
}

var tsVarKeywords = map[string]bool{"const": true, "let": true, "var": true}

type tsInlineTracker struct {
	paramParens    []int
	classBraces    []int
	pendingClass   bool
	parenDepth     int
	brackDepth     int
	braceDepth     int
	inVarBind      bool
	varBindDepth   int
	ternaryAtDepth map[int]int
}

func (st *tsInlineTracker) inParamList() bool {
	return len(st.paramParens) > 0 && st.paramParens[len(st.paramParens)-1] == st.parenDepth
}

func (st *tsInlineTracker) inClassTop() bool {
	return len(st.classBraces) > 0 && st.classBraces[len(st.classBraces)-1] == st.braceDepth && st.parenDepth == 0 && st.brackDepth == 0
}

func (st *tsInlineTracker) totalDepth() int {
	return st.parenDepth + st.brackDepth + st.braceDepth
}

func markTSInlineTypes(toks []tsTok) {
	st := &tsInlineTracker{ternaryAtDepth: map[int]int{}}
	for i := 0; i < len(toks); i++ {
		if toks[i].isType {
			continue
		}
		i = st.step(toks, i)
	}
}

func (st *tsInlineTracker) step(toks []tsTok, i int) int {
	if st.trackKeyword(toks[i]) {
		return i
	}
	switch toks[i].text {
	case "<":
		if end, ok := matchTSAngleGroup(toks, i); ok {
			markRangeType(toks, i, end)
			return end - 1
		}
	case "[":
		st.brackDepth++
	case "]":
		st.brackDepth = max(0, st.brackDepth-1)
	case "{":
		st.openBrace()
	case "}":
		st.closeBrace()
	case "(":
		st.openParen(toks, i)
	case ")":
		return st.closeParen(toks, i)
	case "?", "!":
		return st.handleQuestionOrBang(toks, i)
	case ":":
		return st.handleColon(toks, i)
	default:
		return st.handleAsSatisfies(toks, i)
	}
	return i
}

func (st *tsInlineTracker) trackKeyword(t tsTok) bool {
	if t.kind == tsIdent && t.text == "class" {
		st.pendingClass = true
		return true
	}
	if t.kind == tsIdent && tsVarKeywords[t.text] {
		st.inVarBind = true
		st.varBindDepth = st.totalDepth()
		return true
	}
	if st.inVarBind && st.totalDepth() == st.varBindDepth && (t.text == "=" || t.text == ";" || t.text == "of" || t.text == "in") {
		st.inVarBind = false
	}
	return false
}

func (st *tsInlineTracker) openBrace() {
	st.braceDepth++
	if st.pendingClass {
		st.classBraces = append(st.classBraces, st.braceDepth)
		st.pendingClass = false
	}
}

func (st *tsInlineTracker) closeBrace() {
	if len(st.classBraces) > 0 && st.classBraces[len(st.classBraces)-1] == st.braceDepth {
		st.classBraces = st.classBraces[:len(st.classBraces)-1]
	}
	st.braceDepth = max(0, st.braceDepth-1)
}

func (st *tsInlineTracker) openParen(toks []tsTok, i int) {
	st.parenDepth++
	st.pendingClass = false
	if isTSParamListStart(toks, i) {
		st.paramParens = append(st.paramParens, st.parenDepth)
	}
}

func (st *tsInlineTracker) closeParen(toks []tsTok, i int) int {
	wasParam := st.inParamList()
	if wasParam {
		st.paramParens = st.paramParens[:len(st.paramParens)-1]
	}
	delete(st.ternaryAtDepth, st.parenDepth)
	st.parenDepth = max(0, st.parenDepth-1)
	if wasParam && i+1 < len(toks) && toks[i+1].text == ":" {
		end := skipTSTypeExpr(toks, i+2, false)
		markRangeType(toks, i+1, end)
		return end - 1
	}
	return i
}

func (st *tsInlineTracker) handleQuestionOrBang(toks []tsTok, i int) int {
	if (st.inParamList() || st.inClassTop()) && i+1 < len(toks) && toks[i+1].text == ":" {
		end := skipTSTypeExpr(toks, i+2, false)
		markRangeType(toks, i, end)
		return end - 1
	}
	if toks[i].text == "?" {
		st.ternaryAtDepth[st.parenDepth]++
	}
	return i
}

func (st *tsInlineTracker) handleAsSatisfies(toks []tsTok, i int) int {
	t := toks[i]
	if t.kind == tsIdent && (t.text == "as" || t.text == "satisfies") && i > 0 && toks[i-1].text != "." && toks[i-1].line == t.line {
		end := skipTSAsType(toks, i+1)
		markRangeType(toks, i, end)
		return end - 1
	}
	return i
}

func (st *tsInlineTracker) handleColon(toks []tsTok, i int) int {
	if st.ternaryAtDepth[st.parenDepth] > 0 {
		st.ternaryAtDepth[st.parenDepth]--
		return i
	}
	isVarType := st.inVarBind && st.totalDepth() == st.varBindDepth
	isClassField := st.inClassTop() && i > 0 && (toks[i-1].kind == tsIdent || toks[i-1].text == "]")
	if st.inParamList() || isVarType || isClassField {
		end := skipTSTypeExpr(toks, i+1, false)
		markRangeType(toks, i, end)
		return end - 1
	}
	return i
}
