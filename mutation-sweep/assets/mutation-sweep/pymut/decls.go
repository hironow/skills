package pymut

type pyScope struct {
	indent int
	kind   string // "class" | "def"
	name   string
}

func assignPythonDecls(toks []pyTok) {
	var scopes []pyScope
	topVar := ""
	atLineStart := true

	for i := range toks {
		if toks[i].kind == pyNewline {
			atLineStart = true
			topVar = ""
			continue
		}
		if atLineStart {
			atLineStart = false
			scopes, topVar = updatePythonLineScope(toks, i, scopes)
		}
		toks[i].decl = activePythonDecl(scopes, topVar)
	}
}

func activePythonDecl(scopes []pyScope, topVar string) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "def" {
			return scopes[i].name
		}
	}
	if topVar != "" {
		return topVar
	}
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "class" {
			return scopes[i].name
		}
	}
	return "<module>"
}

func activePythonClass(scopes []pyScope) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "class" {
			return scopes[i].name
		}
	}
	return ""
}

func updatePythonLineScope(toks []pyTok, i int, scopes []pyScope) ([]pyScope, string) {
	col := toks[i].col
	for len(scopes) > 0 && col <= scopes[len(scopes)-1].indent {
		scopes = scopes[:len(scopes)-1]
	}
	head := i
	if toks[head].kind == pyIdent && toks[head].text == "async" && head+1 < len(toks) {
		head++
	}
	if toks[head].kind == pyIdent && head+1 < len(toks) && toks[head+1].kind == pyIdent {
		switch toks[head].text {
		case "class":
			return append(scopes, pyScope{indent: col, kind: "class", name: toks[head+1].text}), ""
		case "def":
			name := toks[head+1].text
			if cls := activePythonClass(scopes); cls != "" {
				name = cls + "." + name
			}
			return append(scopes, pyScope{indent: col, kind: "def", name: name}), ""
		}
	}
	if len(scopes) == 0 && toks[i].kind == pyIdent && !pyExprStopWords[toks[i].text] &&
		i+1 < len(toks) && (toks[i+1].text == "=" || toks[i+1].text == ":") {
		return scopes, toks[i].text
	}
	return scopes, ""
}

// mergePythonCompoundOps marks `for ... in` iteration keywords and merges
// adjacent `is` + `not` -> `is not` and `not` + `in` -> `not in` tokens.
func mergePythonCompoundOps(src []byte, raw []pyTok) []pyTok {
	depth := 0
	var forDepths []int
	for i := range raw {
		switch raw[i].text {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			if depth > 0 {
				depth--
			}
		case "for":
			if raw[i].kind == pyIdent {
				forDepths = append(forDepths, depth)
			}
		case "in":
			if raw[i].kind == pyIdent && len(forDepths) > 0 && forDepths[len(forDepths)-1] == depth {
				forDepths = forDepths[:len(forDepths)-1]
				raw[i].iterIn = true
			}
		}
	}

	var out []pyTok
	for i := 0; i < len(raw); i++ {
		t := raw[i]
		if t.kind == pyIdent && t.text == "is" && i+1 < len(raw) && raw[i+1].kind == pyIdent && raw[i+1].text == "not" {
			nxt := raw[i+1]
			t.text = "is not"
			t.rawFrom = string(src[t.at:nxt.end])
			t.end = nxt.end
			out = append(out, t)
			i++
			continue
		}
		if t.kind == pyIdent && t.text == "not" && i+1 < len(raw) && raw[i+1].kind == pyIdent && raw[i+1].text == "in" && !raw[i+1].iterIn {
			nxt := raw[i+1]
			t.text = "not in"
			t.rawFrom = string(src[t.at:nxt.end])
			t.end = nxt.end
			out = append(out, t)
			i++
			continue
		}
		out = append(out, t)
	}
	return out
}
