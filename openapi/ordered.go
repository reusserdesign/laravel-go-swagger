package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// object is a JSON object that keeps its keys in order, so converting a
// document doesn't reorder it.
type object []member

type member struct {
	key   string
	value any
}

func (o object) get(key string) (any, int) {
	for i, m := range o {
		if m.key == key {
			return m.value, i
		}
	}

	return nil, -1
}

// decodeOrdered decodes JSON into objects, []any, json.Number, string,
// bool, and nil.
func decodeOrdered(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := decodeValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("openapi: unexpected data after the JSON value")
	}

	return value, nil
}

func decodeValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}

	switch token := token.(type) {
	case json.Delim:
		switch token {
		case '{':
			obj := object{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return nil, err
				}
				value, err := decodeValue(decoder)
				if err != nil {
					return nil, err
				}
				obj = append(obj, member{key: key.(string), value: value})
			}
			_, err := decoder.Token()

			return obj, err
		case '[':
			list := []any{}
			for decoder.More() {
				value, err := decodeValue(decoder)
				if err != nil {
					return nil, err
				}
				list = append(list, value)
			}
			_, err := decoder.Token()

			return list, err
		}

		return nil, fmt.Errorf("openapi: unexpected %v", token)
	default:
		return token, nil
	}
}

// encodeOrdered writes value as JSON indented with four spaces.
func encodeOrdered(buf *bytes.Buffer, value any, depth int) {
	indent := func(d int) { buf.WriteString(strings.Repeat("    ", d)) }

	switch value := value.(type) {
	case object:
		if len(value) == 0 {
			buf.WriteString("{}")

			return
		}
		buf.WriteString("{\n")
		for i, m := range value {
			indent(depth + 1)
			buf.WriteString(quoteJSON(m.key))
			buf.WriteString(": ")
			encodeOrdered(buf, m.value, depth+1)
			if i < len(value)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		indent(depth)
		buf.WriteByte('}')
	case []any:
		if len(value) == 0 {
			buf.WriteString("[]")

			return
		}
		buf.WriteString("[\n")
		for i, item := range value {
			indent(depth + 1)
			encodeOrdered(buf, item, depth+1)
			if i < len(value)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		indent(depth)
		buf.WriteByte(']')
	case string:
		buf.WriteString(quoteJSON(value))
	case json.Number:
		buf.WriteString(value.String())
	case bool:
		buf.WriteString(strconv.FormatBool(value))
	case nil:
		buf.WriteString("null")
	}
}

func quoteJSON(s string) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(s)

	return strings.TrimRight(buf.String(), "\n")
}

// to31 rewrites a 3.0 document's nullable schemas as 3.1 writes them, with
// "null" among the types.
func to31(data []byte) ([]byte, error) {
	value, err := decodeOrdered(data)
	if err != nil {
		return nil, err
	}
	value = nullableTypes(value)
	var buf bytes.Buffer
	encodeOrdered(&buf, value, 0)

	return buf.Bytes(), nil
}

func nullableTypes(value any) any {
	switch value := value.(type) {
	case object:
		out := make(object, 0, len(value))
		nullable := false
		if flag, i := value.get("nullable"); i >= 0 {
			nullable, _ = flag.(bool)
		}
		for _, m := range value {
			if m.key == "nullable" {
				if _, isBool := m.value.(bool); isBool {
					continue
				}
			}
			m.value = nullableTypes(m.value)
			if m.key == "type" && nullable {
				if kind, ok := m.value.(string); ok {
					m.value = []any{kind, "null"}
				}
			}
			out = append(out, m)
		}

		return out
	case []any:
		for i := range value {
			value[i] = nullableTypes(value[i])
		}
	}

	return value
}

// YAML converts a JSON document to YAML, keeping the order of its keys.
// Strings are double-quoted, so no value changes type.
func YAML(data []byte) ([]byte, error) {
	value, err := decodeOrdered(data)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	writeYAML(&buf, value, 0)

	return buf.Bytes(), nil
}

// YAML returns the document as YAML.
func (d *Document) YAML() ([]byte, error) {
	data, err := d.JSON()
	if err != nil {
		return nil, err
	}

	return YAML(data)
}

// writeYAML writes value as the body of a block at depth: a mapping or
// sequence on its own lines, or a scalar on the current line.
func writeYAML(buf *bytes.Buffer, value any, depth int) {
	pad := strings.Repeat("  ", depth)

	switch value := value.(type) {
	case object:
		if len(value) == 0 {
			buf.WriteString("{}\n")

			return
		}
		for _, m := range value {
			buf.WriteString(pad)
			buf.WriteString(yamlKey(m.key))
			buf.WriteByte(':')
			writeYAMLChild(buf, m.value, depth)
		}
	case []any:
		if len(value) == 0 {
			buf.WriteString("[]\n")

			return
		}
		for _, item := range value {
			buf.WriteString(pad)
			buf.WriteByte('-')
			if obj, ok := item.(object); ok && len(obj) > 0 {
				// The mapping starts on the dash's line: "- url: ...".
				var nested bytes.Buffer
				writeYAML(&nested, obj, depth+1)
				buf.WriteByte(' ')
				buf.Write(bytes.TrimPrefix(nested.Bytes(), []byte(strings.Repeat("  ", depth+1))))

				continue
			}
			writeYAMLChild(buf, item, depth)
		}
	default:
		buf.WriteString(yamlScalar(value))
		buf.WriteByte('\n')
	}
}

// writeYAMLChild writes the value after a key's colon or a sequence's dash.
func writeYAMLChild(buf *bytes.Buffer, value any, depth int) {
	switch child := value.(type) {
	case object:
		if len(child) == 0 {
			buf.WriteString(" {}\n")

			return
		}
		buf.WriteByte('\n')
		writeYAML(buf, child, depth+1)
	case []any:
		if len(child) == 0 {
			buf.WriteString(" []\n")

			return
		}
		buf.WriteByte('\n')
		writeYAML(buf, child, depth+1)
	default:
		buf.WriteByte(' ')
		buf.WriteString(yamlScalar(child))
		buf.WriteByte('\n')
	}
}

func yamlScalar(value any) string {
	switch value := value.(type) {
	case string:
		return quoteJSON(value)
	case json.Number:
		if f, err := value.Float64(); err == nil && (math.IsInf(f, 0) || math.IsNaN(f)) {
			return quoteJSON(value.String())
		}

		return value.String()
	case bool:
		return strconv.FormatBool(value)
	}

	return "null"
}

// yamlKey leaves plain keys such as /api/users or application/json bare
// and quotes the rest.
func yamlKey(key string) string {
	if key == "" {
		return `""`
	}
	switch strings.ToLower(key) {
	case "y", "n", "yes", "no", "on", "off", "true", "false", "null", "~":
		return quoteJSON(key)
	}
	for _, r := range key {
		ok := r == '/' || r == '.' || r == '_' || r == '-' || r == '$' || r == '+' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return quoteJSON(key)
		}
	}
	if key[0] == '-' || (key[0] >= '0' && key[0] <= '9') {
		return quoteJSON(key)
	}

	return key
}
