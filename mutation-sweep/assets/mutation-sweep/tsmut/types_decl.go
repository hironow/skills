package tsmut

func markRangeType(toks []tsTok, from, to int) {
	for i := from; i < to && i < len(toks); i++ {
		toks[i].isType = true
	}
}

func markTSTypeDecls(toks []tsTok) {
	for i := 0; i < len(toks); i++ {
		if toks[i].isType {
			continue
		}
		t := toks[i]
		if t.kind == tsIdent && (t.text == "import" || t.text == "export") && i+1 < len(toks) && toks[i+1].text == "type" {
			end := skipTSStatement(toks, i)
			markRangeType(toks, i, end)
			i = end - 1
			continue
		}
		if t.kind == tsIdent && t.text == "interface" && atTSDeclStart(toks, i) {
			end := skipTSBlockDecl(toks, i)
			markRangeType(toks, i, end)
			i = end - 1
			continue
		}
		if t.kind == tsIdent && t.text == "type" && atTSDeclStart(toks, i) &&
			i+2 < len(toks) && toks[i+1].kind == tsIdent && (toks[i+2].text == "=" || toks[i+2].text == "<") {
			end := skipTSTypeAlias(toks, i)
			markRangeType(toks, i, end)
			i = end - 1
		}
	}
}

func atTSDeclStart(toks []tsTok, i int) bool {
	if i == 0 {
		return true
	}
	prev := toks[i-1].text
	return prev == ";" || prev == "}" || prev == "{" || prev == "export" || prev == "declare"
}

func skipTSStatement(toks []tsTok, i int) int {
	depth := 0
	for ; i < len(toks); i++ {
		switch toks[i].text {
		case "{", "(", "[":
			depth++
		case "}", ")", "]":
			if depth > 0 {
				depth--
			}
		case ";":
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(toks)
}

func skipTSBlockDecl(toks []tsTok, i int) int {
	for i < len(toks) && toks[i].text != "{" {
		i++
	}
	if i >= len(toks) {
		return len(toks)
	}
	depth := 0
	for ; i < len(toks); i++ {
		switch toks[i].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(toks)
}

func skipTSTypeAlias(toks []tsTok, i int) int {
	for i < len(toks) && toks[i].text != "=" {
		i++
	}
	if i < len(toks) {
		i++ // skip =
	}
	return skipTSTypeExpr(toks, i, true)
}

type tsTypeDepth struct {
	angle, paren, brack, brace int
}

func (d *tsTypeDepth) atZero() bool {
	return d.angle == 0 && d.paren == 0 && d.brack == 0 && d.brace == 0
}

var tsTypeBracePreceders = map[string]bool{":": true, "&": true, "|": true, "=": true}

// skipTSTypeExpr advances over a TypeScript type expression starting at i.
func skipTSTypeExpr(toks []tsTok, i int, stopAtSemiOnly bool) int {
	var d tsTypeDepth
	for ; i < len(toks); i++ {
		if stop, next := d.step(toks, i, stopAtSemiOnly); stop {
			return next
		}
	}
	return len(toks)
}

func (d *tsTypeDepth) step(toks []tsTok, i int, stopAtSemiOnly bool) (bool, int) {
	txt := toks[i].text
	switch txt {
	case "<":
		d.angle++
	case ">":
		if d.angle > 0 {
			d.angle--
		} else if !stopAtSemiOnly && d.atZero() {
			return true, i
		}
	case ">>":
		d.angle = max(0, d.angle-2)
	case "(", "[", "{":
		if txt == "{" && !stopAtSemiOnly && d.atZero() && i > 0 && !tsTypeBracePreceders[toks[i-1].text] {
			return true, i
		}
		d.openBracket(txt)
	case ")", "]", "}":
		if d.atZero() {
			return true, i
		}
		d.closeBracket(txt)
	case ";":
		if d.atZero() {
			if stopAtSemiOnly {
				return true, i + 1
			}
			return true, i
		}
	case ",", "=":
		if !stopAtSemiOnly && d.atZero() {
			return true, i
		}
	case "=>":
		if !stopAtSemiOnly && d.atZero() && i > 0 && toks[i-1].text != ")" {
			return true, i
		}
	}
	return false, i
}

func (d *tsTypeDepth) openBracket(txt string) {
	switch txt {
	case "(":
		d.paren++
	case "[":
		d.brack++
	case "{":
		d.brace++
	}
}

func (d *tsTypeDepth) closeBracket(txt string) {
	switch txt {
	case ")":
		d.paren = max(0, d.paren-1)
	case "]":
		d.brack = max(0, d.brack-1)
	case "}":
		d.brace = max(0, d.brace-1)
	}
}
