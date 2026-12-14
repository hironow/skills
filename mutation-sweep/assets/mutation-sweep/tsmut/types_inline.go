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
	";": true, "?": true, "&&": true, "||": true,
	"===": true, "!==": true, "==": true, "!=": true, "<=": true, ">=": true,
	"+": true, "*": true, "/": true, "%": true, "++": true, "--": true,
	"if": true, "else": true, "return": true, "for": true, "while": true,
	"do": true, "switch": true, "case": true, "throw": true,
	"const": true, "let": true, "var": true,
}

// matchTSAngleGroup reports whether toks[i] ("<") opens a TypeScript generic
// parameter list or generic call/type argument list `<...>`, returning the
// index just past the closing ">".
func matchTSAngleGroup(toks []tsTok, i int) (int, bool) {
	canBeGeneric := i == 0
	if i > 0 {
		prev := toks[i-1]
		canBeGeneric = prev.kind == tsIdent || prev.text == ")" || prev.text == "]" || prev.text == "=" || prev.text == ":"
	}
	if !canBeGeneric {
		return 0, false
	}
	depth, paren, brack, brace := 0, 0, 0, 0
	for j := i; j < len(toks); j++ {
		txt := toks[j].text
		if tsNonGenericTokens[txt] {
			return 0, false
		}
		switch txt {
		case "(":
			paren++
		case ")":
			if paren == 0 {
				return 0, false
			}
			paren--
		case "[":
			brack++
		case "]":
			if brack == 0 {
				return 0, false
			}
			brack--
		case "{":
			brace++
		case "}":
			if brace == 0 {
				return 0, false
			}
			brace--
		case "<":
			depth++
		case ">":
			if paren == 0 && brack == 0 && brace == 0 {
				depth--
				if depth == 0 {
					return checkAfterTSAngle(toks, i, j+1)
				}
			}
		case ">>":
			if paren == 0 && brack == 0 && brace == 0 {
				if depth == 1 {
					return 0, false
				}
				depth -= 2
				if depth == 0 {
					return checkAfterTSAngle(toks, i, j+1)
				}
			}
		}
	}
	return 0, false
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
