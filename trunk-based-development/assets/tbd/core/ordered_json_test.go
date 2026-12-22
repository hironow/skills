package core

import (
	"reflect"
	"testing"
)

func TestJSONObjectMembers(t *testing.T) {
	inner := JSONObject{{"k", "v"}}
	obj := JSONObject{{"a", "first"}, {"o", inner}, {"l", []any{"x"}}, {"a", "last"}}
	if got := obj.text("a"); got != "last" {
		t.Errorf("text(a) = %q: the last of two equal keys counts", got)
	}
	if !reflect.DeepEqual(obj.object("o"), inner) || !reflect.DeepEqual(obj.array("l"), []any{"x"}) {
		t.Errorf("object(o) = %v, array(l) = %v", obj.object("o"), obj.array("l"))
	}
	if obj.object("a") != nil || obj.array("o") != nil || obj.text("l") != "" || obj.get("none") != nil {
		t.Error("a member of another type, or a missing one, must read as empty")
	}
	want := JSONObject{{"a", "first"}, {"o", inner}, {"l", []any{"x"}}, {"a", "new"}, {"b", "added"}}
	if got := obj.with("a", "new").with("b", "added"); !reflect.DeepEqual(got, want) {
		t.Errorf("with = %v, want %v", got, want)
	}
	if obj.text("a") != "last" {
		t.Error("with changed its receiver")
	}
}
