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
	"if": true, "else": true, "return": true, "for": true, "while": true,
	"do": true, "switch": true, "case": true, "throw": true,
	"const": true, "let": true, "var": true,
}

// tsBeforeTypeArguments are what can stand before a < of types besides a name.
var tsBeforeTypeArguments = map[string]bool{")": true, "]": true, "=": true, ":": true}

// tsTypeWords are the names that stand before a ( or a { of a type. After any other name, ( is a call and { a body.
var tsTypeWords = map[string]bool{
	"as": true, "extends": true, "import": true, "in": true, "is": true, "keyof": true, "new": true, "readonly": true,
}

// tsUnnamedGenerics can stand between an = and the type parameters of the value.
var tsUnnamedGenerics = map[string]bool{"async": true, "class": true, "function": true}

// tsTypePrefixes are the names that a type can have before another name, and tsTypeInfixes stand between two of them.
var (
	tsTypePrefixes = map[string]bool{
		"abstract": true, "as": true, "asserts": true, "extends": true, "get": true, "in": true, "infer": true,
		"is": true, "keyof": true, "out": true, "readonly": true, "set": true, "typeof": true, "unique": true,
	}
	tsTypeInfixes = map[string]bool{"as": true, "extends": true, "in": true, "is": true}
)

// tsTypeOps are the operators that a type can hold. take has rules of its own for ? : ; , ... ! - and +.
var tsTypeOps = map[string]bool{".": true, "|": true, "&": true, "=>": true}

// tsBeforeNegativeType are the tokens after which - begins a number. After any other it takes the number away.
var tsBeforeNegativeType = map[string]bool{
	"<": true, ",": true, "|": true, "&": true, ":": true, "?": true, "=": true, "=>": true, "(": true, "[": true,
	"extends": true, "in": true, "is": true,
}

var tsOpening = map[string]string{")": "(", "]": "[", "}": "{"}

// tsTypeLevel is a bracket that is open in a type argument list, with what a : ; or ? in it needs to belong to a type.
type tsTypeLevel struct {
	open      string
	inside    string // the bracket around this one
	before    tsTok  // the token before the bracket
	annotated bool   // the member of an object type has its :
	mapped    bool   // the key of a mapped type has its in
	extends   bool   // a conditional type waits for its ?
	branches  int    // conditional types that wait for their :
	list      bool   // it has a comma
	member    tsTok  // the first token of the member of an object type
}

// needsArrow reports whether the closed bracket was a parameter list, which only => makes a type. In an object type it can
// belong to a method.
func (l *tsTypeLevel) needsArrow() bool {
	return l.open == "(" && l.list && l.before.text != "import" && (l.inside != "{" || l.before.text == ":")
}

// matchTSAngleGroup reports whether toks[i] ("<") opens a TypeScript generic
// parameter list or generic call/type argument list `<...>`, returning the
// index just past the closing ">". Between two comparisons, `a < b, c > (d)`,
// anything can stand that an argument list can hold, so what is no type ends the search.
func matchTSAngleGroup(toks []tsTok, i int) (int, bool) {
	if i > 0 && toks[i-1].kind != tsIdent && !tsBeforeTypeArguments[toks[i-1].text] {
		return 0, false
	}
	levels, hasDefault, needsParams := []tsTypeLevel{{open: "<"}}, false, false
	prev := toks[i]
	for j := i + 1; j < len(toks); j++ {
		txt, top := toks[j].text, &levels[len(levels)-1]
		before := prev
		prev = toks[j]
		if tsNonGenericTokens[txt] || (needsParams && txt != "(") {
			return 0, false
		}
		needsParams = false
		switch txt {
		case "<", "[":
			levels = append(levels, tsTypeLevel{open: txt, inside: top.open, before: before})
		case "<<": // the first argument has type parameters of its own
			levels = append(levels, tsTypeLevel{open: "<", inside: top.open, before: before}, tsTypeLevel{open: "<", inside: "<", before: toks[j]})
		case "(", "{":
			if opensNoTSType(before, txt, top.open) {
				return 0, false
			}
			levels = append(levels, tsTypeLevel{open: txt, inside: top.open, before: before})
		case ")", "]", "}":
			if top.open != tsOpening[txt] || (top.needsArrow() && (j+1 == len(toks) || toks[j+1].text != "=>")) {
				return 0, false
			}
			levels = levels[:len(levels)-1]
		case ">", ">>", ">>>":
			rest, opener, ok := closeTSAngles(levels, txt)
			if !ok {
				return 0, false
			}
			levels, prev, needsParams = rest, opener, opener.namesNoTSType() // g<T>( is a call as g( is
			if len(levels) == 0 {
				return checkAfterTSAngle(toks, i, j+1, hasDefault)
			}
		case "=":
			// The default of a type parameter. In const t = a < b, u = 1 it is the next variable.
			if top.open != "<" || (i > 1 && toks[i-2].text == "=" && !tsUnnamedGenerics[toks[i-1].text]) {
				return 0, false
			}
			hasDefault = true
		default:
			if j+1 == len(toks) || !top.take(before, toks[j], toks[j+1].text) {
				return 0, false
			}
		}
	}
	return 0, false
}

// closeTSAngles closes a < for each > of closing, and returns the levels left and the token before the last < it closed.
func closeTSAngles(levels []tsTypeLevel, closing string) ([]tsTypeLevel, tsTok, bool) {
	var before tsTok
	for range closing {
		if len(levels) == 0 || levels[len(levels)-1].open != "<" || before.namesNoTSType() {
			return nil, tsTok{}, false
		}
		before = levels[len(levels)-1].before
		levels = levels[:len(levels)-1]
	}
	return levels, before, true
}

// namesNoTSType reports whether a < after t belongs to a function type, which has its ( after the type parameters.
func (t tsTok) namesNoTSType() bool { return t.kind == tsOp && t.text != ")" }

// declaresTSParams reports whether toks[after] goes on as a declaration with type parameters does, and not as a call.
func declaresTSParams(toks []tsTok, after int) bool {
	if toks[after].text != "(" {
		return true
	}
	end := findMatchingParen(toks, after) + 1
	if end == 0 || end == len(toks) {
		return false
	}
	next := toks[end]
	if next.kind != tsOp || next.text == "[" {
		return next.line != toks[end-1].line // a signature without a body, and the next one
	}
	return next.text == "{" || next.text == "}" || next.text == "=>" || next.text == ":" || next.text == ";"
}

// besideNoTSType reports whether prev and tok are two values side by side, such as void 0 or await x. The members of an
// object type can stand on lines of their own.
func besideNoTSType(prev, tok tsTok, inside string) bool {
	value := func(t tsTok, open, middle tsTokKind) bool {
		return t.kind != tsOp && t.kind != open && t.kind != middle
	}
	if !value(prev, tsTplHead, tsTplMid) || !value(tok, tsTplMid, tsTplTail) {
		return prev.text == "new" && tok.text == "." // new.target
	}
	return !tsTypePrefixes[prev.text] && !tsTypeInfixes[tok.text] && (inside != "{" || prev.line == tok.line)
}

// opensNoTSType reports whether the bracket after prev is a call or a body. In an object type, name( is a method.
func opensNoTSType(prev tsTok, bracket, inside string) bool {
	if bracket == "(" && inside == "{" {
		return false
	}
	return (prev.kind == tsIdent && !tsTypeWords[prev.text]) || prev.text == ")" || prev.text == "]"
}

// take reads a token between prev and next, and reports whether it can belong to a type.
func (l *tsTypeLevel) take(prev, tok tsTok, next string) bool {
	if besideNoTSType(prev, tok, l.open) {
		return false
	}
	if l.open == "{" && beginsMember(prev, tok) {
		l.member = tok
	}
	switch tok.text {
	case "extends":
		l.extends = prev.text != "." && next != ":"
	case "in":
		l.mapped = l.open == "[" && l.inside == "{"
		variance := l.open == "<" && (prev.text == "<" || prev.text == ",")
		return l.mapped || variance || prev.text == "." || next == ":" || next == "?" || (l.member == tok && (next == "(" || next == "<"))
	case "as":
		return l.mapped || next == ":" // [K in T as X], or a member of this name
	case "?":
		return (l.open == "{" && l.member == prev) || l.takeQuestion(next)
	case ":":
		return l.takeColon()
	case ";":
		ok := l.open == "{" && l.annotated
		l.annotated, l.extends = false, false
		return ok
	case ",":
		l.extends, l.list = false, true
	default:
		return isTSTypeToken(prev, tok, next, l.open)
	}
	return true
}

// takeQuestion reads the ? of an optional name or of a conditional type. In an expression a value is next.
func (l *tsTypeLevel) takeQuestion(next string) bool {
	if next == ":" || next == "," || next == ")" || next == "]" {
		return true
	}
	if !l.extends {
		return false
	}
	l.extends = false
	l.branches++
	return true
}

// beginsMember reports whether tok is the first token of a member of an object type.
func beginsMember(prev, tok tsTok) bool {
	return prev.text == "{" || prev.text == ";" || prev.text == "," || (prev.line != tok.line && prev.text != ":")
}

func (l *tsTypeLevel) takeColon() bool {
	if l.branches > 0 {
		l.branches--
		return true
	}
	l.annotated = true
	return l.open != "<"
}

// isTSTypeToken reports whether a type can hold tok whatever came before in it.
func isTSTypeToken(prev, tok tsTok, next, inside string) bool {
	switch {
	case tok.kind != tsOp:
		return !strings.HasPrefix(tok.text, "/") // a regular expression
	case tok.text == "...":
		return inside != "{"
	case tok.text == "!":
		return !tok.prefixNot
	case tok.text != "-" && tok.text != "+":
		return tsTypeOps[tok.text]
	case next == "readonly" || next == "?": // of a mapped type
		return true
	default:
		begins := tsBeforeNegativeType[prev.text] || prev.kind == tsTplHead || prev.kind == tsTplMid
		return tok.text == "-" && begins && next != "" && next[0] >= '0' && next[0] <= '9'
	}
}

func checkAfterTSAngle(toks []tsTok, start, after int, hasDefault bool) (int, bool) {
	if after >= len(toks) || (hasDefault && !declaresTSParams(toks, after)) {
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
