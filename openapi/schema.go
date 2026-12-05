package openapi

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Schema is a JSON Schema as OpenAPI 3.0 writes it. A document declaring
// 3.1 writes Nullable as a "null" type.
type Schema struct {
	Ref                  string     `json:"$ref,omitempty"`
	Type                 string     `json:"type,omitempty"`
	Format               string     `json:"format,omitempty"`
	Title                string     `json:"title,omitempty"`
	Description          string     `json:"description,omitempty"`
	Default              any        `json:"default,omitempty"`
	Example              any        `json:"example,omitempty"`
	Enum                 []any      `json:"enum,omitempty"`
	Nullable             bool       `json:"nullable,omitempty"`
	ReadOnly             bool       `json:"readOnly,omitempty"`
	WriteOnly            bool       `json:"writeOnly,omitempty"`
	Deprecated           bool       `json:"deprecated,omitempty"`
	Pattern              string     `json:"pattern,omitempty"`
	Minimum              *float64   `json:"minimum,omitempty"`
	Maximum              *float64   `json:"maximum,omitempty"`
	MinLength            *int       `json:"minLength,omitempty"`
	MaxLength            *int       `json:"maxLength,omitempty"`
	MinItems             *int       `json:"minItems,omitempty"`
	MaxItems             *int       `json:"maxItems,omitempty"`
	Items                *Schema    `json:"items,omitempty"`
	Properties           Properties `json:"properties,omitzero"`
	Required             []string   `json:"required,omitempty"`
	AdditionalProperties *Schema    `json:"additionalProperties,omitempty"`
	AllOf                []*Schema  `json:"allOf,omitempty"`
	OneOf                []*Schema  `json:"oneOf,omitempty"`
	AnyOf                []*Schema  `json:"anyOf,omitempty"`
}

// Property is one of an object schema's properties.
type Property struct {
	Name   string
	Schema *Schema
}

// Properties are an object schema's properties, in the order they're
// written, which is the order of a struct's fields.
type Properties []Property

// Get returns the schema of the property called name, or nil.
func (p Properties) Get(name string) *Schema {
	for _, property := range p {
		if property.Name == name {
			return property.Schema
		}
	}

	return nil
}

// Set replaces the property called name, or adds it at the end.
func (p *Properties) Set(name string, schema *Schema) {
	for i, property := range *p {
		if property.Name == name {
			(*p)[i].Schema = schema

			return
		}
	}
	*p = append(*p, Property{Name: name, Schema: schema})
}

// MarshalJSON writes the properties as an object in their order.
func (p Properties) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, property := range p {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteString(quoteJSON(property.Name))
		buf.WriteByte(':')
		value, err := json.Marshal(property.Schema)
		if err != nil {
			return nil, err
		}
		buf.Write(value)
	}
	buf.WriteByte('}')

	return buf.Bytes(), nil
}

// UnmarshalJSON reads an object of schemas, keeping its order.
func (p *Properties) UnmarshalJSON(data []byte) error {
	value, err := decodeOrdered(data)
	if err != nil {
		return err
	}
	obj, ok := value.(object)
	if !ok {
		return errors.New("openapi: properties must be an object")
	}
	*p = nil
	for _, m := range obj {
		raw, err := json.Marshal(plain(m.value))
		if err != nil {
			return err
		}
		schema := &Schema{}
		if err := json.Unmarshal(raw, schema); err != nil {
			return err
		}
		*p = append(*p, Property{Name: m.key, Schema: schema})
	}

	return nil
}

// plain turns ordered objects back into maps for encoding/json.
func plain(value any) any {
	switch value := value.(type) {
	case object:
		out := make(map[string]any, len(value))
		for _, m := range value {
			out[m.key] = plain(m.value)
		}

		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = plain(item)
		}

		return out
	}

	return value
}

// Ref returns a schema that refers to the component schema called name.
func Ref(name string) *Schema {
	return &Schema{Ref: "#/components/schemas/" + name}
}

// Schemer is implemented by a type that describes its own schema, such as a
// type that marshals to JSON differently from its fields.
type Schemer interface {
	OpenAPISchema() *Schema
}

// Schemas derives schemas from Go types, and keeps each named struct type
// as a component that the schemas refer to. One Schemas belongs to one
// document.
type Schemas struct {
	components map[string]*Schema
	names      map[reflect.Type]string
}

// NewSchemas returns an empty Schemas.
func NewSchemas() *Schemas {
	return &Schemas{components: map[string]*Schema{}, names: map[reflect.Type]string{}}
}

// SchemaOf returns T's schema, a reference for a named struct type.
func SchemaOf[T any](s *Schemas) *Schema {
	return s.For(reflect.TypeFor[T]())
}

// Components returns the component schemas the derived schemas refer to.
func (s *Schemas) Components() map[string]*Schema {
	return maps.Clone(s.components)
}

// Add adds a component schema under name, unless one with that name exists,
// and reports whether it did.
func (s *Schemas) Add(name string, schema *Schema) bool {
	if _, taken := s.components[name]; taken {
		return false
	}
	s.components[name] = schema

	return true
}

// Has reports whether a component schema called name exists.
func (s *Schemas) Has(name string) bool {
	_, ok := s.components[name]

	return ok
}

// Name returns the component name of a named struct type, once its schema
// has been derived.
func (s *Schemas) Name(t reflect.Type) (string, bool) {
	name, ok := s.names[t]

	return name, ok
}

var (
	timeType          = reflect.TypeFor[time.Time]()
	durationType      = reflect.TypeFor[time.Duration]()
	rawMessageType    = reflect.TypeFor[json.RawMessage]()
	schemerType       = reflect.TypeFor[Schemer]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
)

// For returns t's schema. A named struct type becomes a component, and the
// schema refers to it.
func (s *Schemas) For(t reflect.Type) *Schema {
	if t == nil {
		return &Schema{}
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Interface {
		return &Schema{}
	}

	if reflect.PointerTo(t).Implements(schemerType) {
		if schema := reflect.New(t).Interface().(Schemer).OpenAPISchema(); schema != nil {
			return schema
		}
	}
	switch {
	case t == timeType:
		return &Schema{Type: "string", Format: "date-time"}
	case t == durationType:
		return &Schema{Type: "integer", Format: "int64"}
	case t == rawMessageType || t.Kind() == reflect.Interface:
		return &Schema{}
	case t.Kind() != reflect.Struct && (t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)):
		return &Schema{Type: "string"}
	case t.Kind() == reflect.Struct && !t.Implements(jsonMarshalerType) && !reflect.PointerTo(t).Implements(jsonMarshalerType) &&
		(t.Implements(textMarshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)):
		return &Schema{Type: "string"}
	}

	switch t.Kind() {
	case reflect.String:
		return &Schema{Type: "string"}
	case reflect.Bool:
		return &Schema{Type: "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return &Schema{Type: "integer"}
	case reflect.Int64, reflect.Uint64:
		return &Schema{Type: "integer", Format: "int64"}
	case reflect.Float32:
		return &Schema{Type: "number", Format: "float"}
	case reflect.Float64:
		return &Schema{Type: "number", Format: "double"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return &Schema{Type: "string", Format: "byte"}
		}

		return &Schema{Type: "array", Items: s.For(t.Elem())}
	case reflect.Map:
		return &Schema{Type: "object", AdditionalProperties: s.For(t.Elem())}
	case reflect.Struct:
		if t.Name() == "" {
			return s.object(t)
		}
		if name, ok := s.names[t]; ok {
			return Ref(name)
		}
		name := s.componentName(t)
		s.names[t] = name
		// Reserved first, so a type that refers to itself finds its name.
		s.components[name] = &Schema{Type: "object"}
		s.components[name] = s.object(t)

		return Ref(name)
	}

	return &Schema{}
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// componentName names t's component after the type, such as User, then its
// package, such as models.User, when another type took the name.
func (s *Schemas) componentName(t reflect.Type) string {
	name := typeName(t.Name())
	if _, taken := s.components[name]; !taken {
		return name
	}
	pkg := t.PkgPath()
	qualified := typeName(pkg[strings.LastIndex(pkg, "/")+1:] + "." + t.Name())
	if _, taken := s.components[qualified]; !taken {
		return qualified
	}
	full := unsafeName.ReplaceAllString(strings.ReplaceAll(pkg, "/", "."), "_") + "." + typeName(t.Name())
	for i := 2; ; i++ {
		candidate := full
		if i > 2 {
			candidate += strconv.Itoa(i)
		}
		if _, taken := s.components[candidate]; !taken {
			return candidate
		}
	}
}

// typeName makes a Go type's name, such as Page[app/models.User], a
// component name, Page_User.
func typeName(name string) string {
	base, args, generic := strings.Cut(name, "[")
	if !generic {
		return unsafeName.ReplaceAllString(name, "_")
	}
	parts := []string{base}
	for arg := range strings.SplitSeq(strings.TrimSuffix(args, "]"), ",") {
		arg = arg[strings.LastIndex(arg, ".")+1:]
		parts = append(parts, arg)
	}

	return unsafeName.ReplaceAllString(strings.Join(parts, "_"), "_")
}

func (s *Schemas) object(t reflect.Type) *Schema {
	schema := &Schema{Type: "object"}
	s.fields(t, schema)
	if schema.Properties == nil {
		schema.Properties = Properties{}
	}

	return schema
}

// fields adds t's fields to schema as encoding/json would marshal them.
func (s *Schemas) fields(t reflect.Type, schema *Schema) {
	for field := range t.Fields() {
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if field.Anonymous && name == "" {
			embedded := field.Type
			for embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				s.fields(embedded, schema)

				continue
			}
		}
		if !field.IsExported() {
			continue
		}
		if name == "" {
			name = field.Name
		}

		property := s.For(field.Type)
		if hasOption(options, "string") && (property.Type == "integer" || property.Type == "number" || property.Type == "boolean") {
			property = &Schema{Type: "string"}
		}
		property = ApplyTags(property, field.Tag.Get, field.Type.Kind() == reflect.Pointer)
		schema.Properties.Set(name, property)
		if !hasOption(options, "omitempty") && !hasOption(options, "omitzero") && field.Type.Kind() != reflect.Pointer {
			if !slices.Contains(schema.Required, name) {
				schema.Required = append(schema.Required, name)
			}
		}
	}
}

func hasOption(options, option string) bool {
	for given := range strings.SplitSeq(options, ",") {
		if given == option {
			return true
		}
	}

	return false
}

// ApplyTags adds the keywords a struct field's tags give to its schema,
// which tag looks up:
//
//   - description, title, format, pattern, and example.
//   - enum: the values allowed, separated by commas.
//   - default: the value used when the field is left out.
//   - min and max: a number's least and greatest value, a string's shortest
//     and longest length, or an array's fewest and most items.
//   - deprecated, readonly, and writeonly, when "true".
//
// A pointer field, given as nullable, is nullable. A schema that refers to a
// component is wrapped in allOf so the keywords aren't ignored.
func ApplyTags(schema *Schema, tag func(key string) string, nullable bool) *Schema {
	keywords := &Schema{}
	set := false
	text := func(key string, into *string) {
		if value := tag(key); value != "" {
			*into, set = value, true
		}
	}
	text("description", &keywords.Description)
	text("title", &keywords.Title)
	text("format", &keywords.Format)
	text("pattern", &keywords.Pattern)

	kind := schema.Type
	if value := tag("example"); value != "" {
		keywords.Example, set = Typed(kind, value), true
	}
	if value := tag("default"); value != "" {
		keywords.Default, set = Typed(kind, value), true
	}
	if values := tag("enum"); values != "" {
		for value := range strings.SplitSeq(values, ",") {
			keywords.Enum = append(keywords.Enum, Typed(kind, strings.TrimSpace(value)))
		}
		set = true
	}
	for _, bound := range []string{"min", "max"} {
		value := tag(bound)
		if value == "" {
			continue
		}
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			continue
		}
		SetBound(keywords, kind, bound, number)
		set = true
	}
	flag := func(key string, into *bool) {
		if tag(key) == "true" {
			*into, set = true, true
		}
	}
	flag("deprecated", &keywords.Deprecated)
	flag("readonly", &keywords.ReadOnly)
	flag("writeonly", &keywords.WriteOnly)
	if nullable && schema.Ref == "" {
		keywords.Nullable, set = true, true
	}
	if !set {
		return schema
	}

	if schema.Ref != "" {
		keywords.AllOf = []*Schema{schema}

		return keywords
	}
	merged := *schema
	merge(&merged, keywords)

	return &merged
}

// merge copies the keywords set in from onto into.
func merge(into, from *Schema) {
	if from.Description != "" {
		into.Description = from.Description
	}
	if from.Title != "" {
		into.Title = from.Title
	}
	if from.Format != "" {
		into.Format = from.Format
	}
	if from.Pattern != "" {
		into.Pattern = from.Pattern
	}
	if from.Example != nil {
		into.Example = from.Example
	}
	if from.Default != nil {
		into.Default = from.Default
	}
	if from.Enum != nil {
		into.Enum = from.Enum
	}
	into.Minimum = cmpOr(from.Minimum, into.Minimum)
	into.Maximum = cmpOr(from.Maximum, into.Maximum)
	into.MinLength = cmpOr(from.MinLength, into.MinLength)
	into.MaxLength = cmpOr(from.MaxLength, into.MaxLength)
	into.MinItems = cmpOr(from.MinItems, into.MinItems)
	into.MaxItems = cmpOr(from.MaxItems, into.MaxItems)
	into.Deprecated = into.Deprecated || from.Deprecated
	into.ReadOnly = into.ReadOnly || from.ReadOnly
	into.WriteOnly = into.WriteOnly || from.WriteOnly
	into.Nullable = into.Nullable || from.Nullable
}

func cmpOr[T any](values ...*T) *T {
	for _, value := range values {
		if value != nil {
			return value
		}
	}

	return nil
}

// SetBound sets the keyword that bounds a value of kind on its side, min or
// max: a number's value, a string's length, or an array's items.
func SetBound(schema *Schema, kind, side string, value float64) {
	n := int(value)
	switch {
	case kind == "string" && side == "min":
		schema.MinLength = &n
	case kind == "string":
		schema.MaxLength = &n
	case kind == "array" && side == "min":
		schema.MinItems = &n
	case kind == "array":
		schema.MaxItems = &n
	case side == "min":
		schema.Minimum = &value
	default:
		schema.Maximum = &value
	}
}

// Typed returns text as a value of the schema type kind, such as 3 for an
// integer, so examples and enums keep their JSON types.
func Typed(kind, text string) any {
	switch kind {
	case "integer":
		if number, err := strconv.ParseInt(text, 10, 64); err == nil {
			return number
		}
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
	case "number":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
	case "boolean":
		if flag, err := strconv.ParseBool(text); err == nil {
			return flag
		}
	}

	return text
}
