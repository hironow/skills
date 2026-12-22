package core

import "slices"

type JSONMember struct {
	Key   string
	Value any
}

// JSONObject keeps the members of a JSON object in the order of the file, so writing it back changes only what was
// edited. A value is a JSONObject, an []any, or a scalar.
type JSONObject []JSONMember

func (o JSONObject) index(key string) int {
	for i, m := range slices.Backward(o) {
		if m.Key == key {
			return i
		}
	}
	return -1
}

func (o JSONObject) get(key string) any {
	if i := o.index(key); i >= 0 {
		return o[i].Value
	}
	return nil
}

func (o JSONObject) with(key string, value any) JSONObject {
	out := slices.Clone(o)
	if i := o.index(key); i >= 0 {
		out[i].Value = value
		return out
	}
	return append(out, JSONMember{Key: key, Value: value})
}

func (o JSONObject) object(key string) JSONObject {
	v, _ := o.get(key).(JSONObject)
	return v
}

func (o JSONObject) array(key string) []any {
	v, _ := o.get(key).([]any)
	return v
}

func (o JSONObject) text(key string) string {
	v, _ := o.get(key).(string)
	return v
}
