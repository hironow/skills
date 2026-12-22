package main

import "testing"

func TestJSONObjectRoundTrip(t *testing.T) {
	const text = `{
  "z": {
    "b": 1.50,
    "a": -2
  },
  "a": [
    true,
    null,
    12345678901234567890,
    "x && <y> \"q\" \\ あ",
    {},
    []
  ],
  "a": "again"
}
`
	obj, err := decodeJSONObject([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encodeJSONObject(obj)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != text {
		t.Errorf("round trip =\n%s\nwant\n%s", got, text)
	}
	for _, broken := range []string{"", `{"a":1} x`, `{"a":1,}`, `{"a" 1}`, `{"a":[1 2]}`, `{"a":1`, `[]`} {
		if obj, err := decodeJSONObject([]byte(broken)); err == nil {
			t.Errorf("%q was read as %v", broken, obj)
		}
	}
}
