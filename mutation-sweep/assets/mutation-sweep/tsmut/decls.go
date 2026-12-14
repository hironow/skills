package tsmut

type tsScope struct {
	kind       string // "class", "decl"
	name       string
	braceDepth int
}

func assignTSDecls(toks []tsTok) {
	var scopes []tsScope
	braceDepth := 0
	var pendingScope *tsScope
	topVarDecl := ""

	for i := range toks {
		if toks[i].isType {
			continue
		}
		t := toks[i]
		if nextScope, nextVar := detectTSScopeHeader(toks, i, scopes, braceDepth); nextScope != nil {
			pendingScope = nextScope
		} else if nextVar != "" {
			topVarDecl = nextVar
		}
		if t.text == "{" {
			braceDepth++
			if pendingScope != nil {
				pendingScope.braceDepth = braceDepth
				scopes = append(scopes, *pendingScope)
				pendingScope = nil
			}
		}
		toks[i].decl = activeTSDecl(scopes, topVarDecl)
		if t.text == "}" {
			for len(scopes) > 0 && scopes[len(scopes)-1].braceDepth == braceDepth {
				scopes = scopes[:len(scopes)-1]
			}
			braceDepth = max(0, braceDepth-1)
		}
		if (t.text == "}" || t.text == ";") && braceDepth == 0 {
			topVarDecl = ""
		}
	}
}

func activeTSDecl(scopes []tsScope, topVarDecl string) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "decl" {
			return scopes[i].name
		}
	}
	if topVarDecl != "" {
		return topVarDecl
	}
	return "<module>"
}

func activeTSClass(scopes []tsScope) string {
	for i := len(scopes) - 1; i >= 0; i-- {
		if scopes[i].kind == "class" {
			return scopes[i].name
		}
	}
	return ""
}

func detectTSScopeHeader(toks []tsTok, i int, scopes []tsScope, braceDepth int) (*tsScope, string) {
	t := toks[i]
	if t.kind != tsIdent {
		return nil, ""
	}
	switch {
	case t.text == "class":
		if name := nextRuntimeIdent(toks, i+1); name != "" {
			return &tsScope{kind: "class", name: name}, ""
		}
	case t.text == "function":
		if name := nextRuntimeIdent(toks, i+1); name != "" {
			return &tsScope{kind: "decl", name: name}, ""
		}
	case tsVarKeywords[t.text] && braceDepth == 0 && i+1 < len(toks) && toks[i+1].kind == tsIdent:
		return nil, toks[i+1].text
	case len(scopes) > 0 && scopes[len(scopes)-1].kind == "class" && scopes[len(scopes)-1].braceDepth == braceDepth && isClassMethodStart(toks, i):
		return &tsScope{kind: "decl", name: activeTSClass(scopes) + "." + t.text}, ""
	}
	return nil, ""
}

func nextRuntimeIdent(toks []tsTok, i int) string {
	for ; i < len(toks); i++ {
		if toks[i].isType {
			continue
		}
		if toks[i].kind == tsIdent {
			return toks[i].text
		}
		return ""
	}
	return ""
}

func isClassMethodStart(toks []tsTok, i int) bool {
	w := toks[i].text
	if w == "async" || w == "static" || w == "public" || w == "private" || w == "protected" || w == "readonly" || w == "get" || w == "set" || w == "override" {
		return false
	}
	j := i + 1
	for j < len(toks) && toks[j].isType {
		j++
	}
	return j < len(toks) && toks[j].text == "("
}
