package main

import (
	"bytes"

	"github.com/goccy/go-json"

	"github.com/hironow/skills/trunk-based-development/assets/tbd/core"
)

func decodeJSONObject(raw []byte) (core.JSONObject, error) {
	var valid map[string]any
	if err := json.Unmarshal(raw, &valid); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := nextJSONValue(dec)
	obj, _ := v.(core.JSONObject)
	return obj, err
}

func nextJSONValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		obj := core.JSONObject{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := nextJSONValue(dec)
			if err != nil {
				return nil, err
			}
			name, _ := key.(string)
			obj = append(obj, core.JSONMember{Key: name, Value: value})
		}
		_, err = dec.Token()
		return obj, err
	case json.Delim('['):
		list := []any{}
		for dec.More() {
			value, err := nextJSONValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err = dec.Token()
		return list, err
	default:
		return token, nil
	}
}

func encodeJSONObject(obj core.JSONObject) ([]byte, error) {
	var compact, out bytes.Buffer
	if err := writeJSONValue(&compact, obj); err != nil {
		return nil, err
	}
	if err := json.Indent(&out, compact.Bytes(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func writeJSONValue(b *bytes.Buffer, v any) error {
	switch v := v.(type) {
	case core.JSONObject:
		b.WriteByte('{')
		for i, m := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSONValue(b, m.Key); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := writeJSONValue(b, m.Value); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSONValue(b, item); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	default:
		raw, err := json.MarshalWithOption(v, json.DisableHTMLEscape())
		if err != nil {
			return err
		}
		b.Write(raw)
	}
	return nil
}
