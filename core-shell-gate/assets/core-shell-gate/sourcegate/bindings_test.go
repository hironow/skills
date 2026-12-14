package sourcegate

import (
	"testing"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/javascript"
)

func TestImportedBindingAndShadowedParameter(t *testing.T) {
	src := []byte("import {ok as decide} from './core.js'; const ns=require('./core.js'); function run(decide){return decide()}")
	lang := javascript.Language()
	tree, err := ts.NewParser(lang).Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Release()
	root := syntax{tree.RootNode(), lang, src}
	a := inspection{findings: &findings{}, file: "shell.js", pure: map[string]bool{"core.js": true}, bindings: map[string]string{}}
	a.readImport(root.child(0))
	a.commonJS(root.child(1))
	a.invalidateBindings(root)
	fn := root.child(2)
	call := fn.field("body").child(0).child(0)
	if !a.coreCall(call) || a.bindings["ns"] != "*" {
		t.Fatal(a.bindings)
	}
	if a.localBindings(fn).coreCall(call) {
		t.Fatal("parameter shadows the imported function")
	}
}
