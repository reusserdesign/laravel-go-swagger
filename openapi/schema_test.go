package openapi_test

import (
	"encoding/json"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

type Address struct {
	Street string `json:"street"`
}

type Audit struct {
	CreatedAt time.Time `json:"created_at"`
}

type Account struct {
	Audit
	ID       int64             `json:"id,string" example:"7"`
	Name     string            `json:"name" description:"The account's name" min:"1" max:"80"`
	Email    string            `json:"email,omitempty" format:"email"`
	Role     string            `json:"role" enum:"admin, member" default:"member"`
	Score    float64           `json:"score" min:"0" max:"1"`
	Tags     []string          `json:"tags" max:"5"`
	Meta     map[string]int    `json:"meta,omitzero"`
	Avatar   []byte            `json:"avatar"`
	Address  *Address          `json:"address"`
	Billing  Address           `json:"billing" description:"Where invoices go"`
	Raw      json.RawMessage   `json:"raw"`
	Any      any               `json:"any"`
	Ignored  string            `json:"-"`
	Dash     string            `json:"-,"`
	NoTag    bool              ``
	Old      string            `json:"old" deprecated:"true" readonly:"true"`
	IP       net.IP            `json:"ip"`
	Timeout  time.Duration     `json:"timeout"`
	Children []Account         `json:"children,omitempty"`
	Labels   map[string]string `json:"labels"`
	private  string
}

func object(t *testing.T, schema *openapi.Schema) map[string]any {
	t.Helper()
	body, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}

	return out
}

func TestANamedStructBecomesAComponent(t *testing.T) {
	schemas := openapi.NewSchemas()
	ref := openapi.SchemaOf[*Account](schemas)
	if ref.Ref != "#/components/schemas/Account" {
		t.Fatalf("got %+v, want a reference to Account", ref)
	}

	components := schemas.Components()
	account := components["Account"]
	if account == nil || components["Address"] == nil {
		t.Fatalf("got components %v, want Account and Address", components)
	}

	var names []string
	for _, property := range account.Properties {
		names = append(names, property.Name)
	}
	want := "created_at id name email role score tags meta avatar address billing raw any - NoTag old ip timeout children labels"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("got properties %s, want %s in field order", got, want)
	}

	check := func(name string, want map[string]any) {
		t.Helper()
		got := object(t, account.Properties.Get(name))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	check("created_at", map[string]any{"type": "string", "format": "date-time"})
	check("id", map[string]any{"type": "string", "example": "7"})
	check("name", map[string]any{"type": "string", "description": "The account's name", "minLength": 1.0, "maxLength": 80.0})
	check("email", map[string]any{"type": "string", "format": "email"})
	check("role", map[string]any{"type": "string", "enum": []any{"admin", "member"}, "default": "member"})
	check("score", map[string]any{"type": "number", "format": "double", "minimum": 0.0, "maximum": 1.0})
	check("tags", map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 5.0})
	check("meta", map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}})
	check("avatar", map[string]any{"type": "string", "format": "byte"})
	check("address", map[string]any{"$ref": "#/components/schemas/Address"})
	check("billing", map[string]any{"description": "Where invoices go", "allOf": []any{map[string]any{"$ref": "#/components/schemas/Address"}}})
	check("raw", map[string]any{})
	check("any", map[string]any{})
	check("NoTag", map[string]any{"type": "boolean"})
	check("old", map[string]any{"type": "string", "deprecated": true, "readOnly": true})
	check("ip", map[string]any{"type": "string"})
	check("timeout", map[string]any{"type": "integer", "format": "int64"})
	check("children", map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Account"}})

	wantRequired := "created_at id name role score tags avatar billing raw any - NoTag old ip timeout labels"
	if got := strings.Join(account.Required, " "); got != wantRequired {
		t.Errorf("got required %s, want %s", got, wantRequired)
	}
}

type Count int

type Timestamped struct {
	At *time.Time `json:"at"`
	N  *int       `json:"n" example:"3"`
}

func TestPrimitivesAndPointers(t *testing.T) {
	schemas := openapi.NewSchemas()
	cases := map[reflect.Type]map[string]any{
		reflect.TypeFor[string]():          {"type": "string"},
		reflect.TypeFor[bool]():            {"type": "boolean"},
		reflect.TypeFor[int]():             {"type": "integer"},
		reflect.TypeFor[uint64]():          {"type": "integer", "format": "int64"},
		reflect.TypeFor[float32]():         {"type": "number", "format": "float"},
		reflect.TypeFor[Count]():           {"type": "integer"},
		reflect.TypeFor[[]int]():           {"type": "array", "items": map[string]any{"type": "integer"}},
		reflect.TypeFor[[2]string]():       {"type": "array", "items": map[string]any{"type": "string"}},
		reflect.TypeFor[struct{ A int }](): {"type": "object", "properties": map[string]any{"A": map[string]any{"type": "integer"}}, "required": []any{"A"}},
		reflect.TypeFor[struct{}]():        {"type": "object", "properties": map[string]any{}},
		nil:                                {},
	}
	for typ, want := range cases {
		if got := object(t, schemas.For(typ)); !reflect.DeepEqual(got, want) {
			t.Errorf("%v: got %v, want %v", typ, got, want)
		}
	}

	openapi.SchemaOf[Timestamped](schemas)
	stamped := schemas.Components()["Timestamped"]
	if got := object(t, stamped.Properties.Get("at")); !reflect.DeepEqual(got, map[string]any{"type": "string", "format": "date-time", "nullable": true}) {
		t.Errorf("a pointer field: got %v, want a nullable date-time", got)
	}
	if got := object(t, stamped.Properties.Get("n")); !reflect.DeepEqual(got, map[string]any{"type": "integer", "example": 3.0, "nullable": true}) {
		t.Errorf("a pointer field with an example: got %v", got)
	}
	if len(stamped.Required) != 0 {
		t.Errorf("pointer fields are required: %v", stamped.Required)
	}
}

type Money struct{ Cents int }

func (Money) OpenAPISchema() *openapi.Schema {
	return &openapi.Schema{Type: "string", Pattern: `^\d+\.\d{2}$`}
}

type Code struct{ value string }

func (c Code) MarshalText() ([]byte, error) { return []byte(c.value), nil }

type Price struct {
	Amount Money `json:"amount"`
	Code   Code  `json:"code"`
}

func TestTypesThatDescribeThemselves(t *testing.T) {
	schemas := openapi.NewSchemas()
	openapi.SchemaOf[Price](schemas)
	price := schemas.Components()["Price"]
	if got := price.Properties.Get("amount"); got.Type != "string" || got.Pattern == "" {
		t.Errorf("a Schemer: got %+v", got)
	}
	if got := price.Properties.Get("code"); got.Type != "string" {
		t.Errorf("a TextMarshaler: got %+v", got)
	}
	if schemas.Has("Money") || schemas.Has("Code") {
		t.Error("types that describe themselves became components")
	}
}

type Page[T any] struct {
	Data []T `json:"data"`
}

func TestComponentNames(t *testing.T) {
	schemas := openapi.NewSchemas()
	if ref := openapi.SchemaOf[Page[Address]](schemas); ref.Ref != "#/components/schemas/Page_Address" {
		t.Errorf("a generic type: got %s", ref.Ref)
	}
	if ref := openapi.SchemaOf[Address](schemas); ref.Ref != "#/components/schemas/Address" {
		t.Errorf("got %s", ref.Ref)
	}
	if name, ok := schemas.Name(reflect.TypeFor[Address]()); !ok || name != "Address" {
		t.Errorf("Name: got %q, %v", name, ok)
	}
	if ref := openapi.SchemaOf[*AddressAgain](schemas); ref.Ref != "#/components/schemas/AddressAgain" {
		t.Errorf("got %s", ref.Ref)
	}
	if local := openapi.SchemaOf[struct{ Address }](schemas); local.Type != "object" || local.Properties.Get("street") == nil {
		t.Errorf("an anonymous struct with an embedded one: got %+v", local)
	}
	if !schemas.Add("Custom", &openapi.Schema{Type: "string"}) || schemas.Add("Custom", &openapi.Schema{}) {
		t.Error("Add replaced a component, or didn't add one")
	}
}

type AddressAgain Address

func TestACollidingNameIsQualified(t *testing.T) {
	schemas := openapi.NewSchemas()
	openapi.SchemaOf[Address](schemas)
	type Address struct{ Other bool }
	ref := openapi.SchemaOf[Address](schemas)
	if ref.Ref != "#/components/schemas/openapi_test.Address" {
		t.Errorf("got %s, want the package-qualified name", ref.Ref)
	}
	func() {
		type Address struct{ Third bool }
		third := openapi.SchemaOf[Address](schemas)
		if !strings.HasPrefix(third.Ref, "#/components/schemas/github.com.reusserdesign") {
			t.Errorf("a third Address: got %s, want the full package path", third.Ref)
		}
	}()
}

func TestApplyTagsOnAReference(t *testing.T) {
	ref := openapi.Ref("User")
	tags := reflect.StructTag(`description:"The owner" nullable:"x"`)
	got := openapi.ApplyTags(ref, tags.Get, true)
	if got.Ref != "" || len(got.AllOf) != 1 || got.AllOf[0] != ref || got.Description != "The owner" || got.Nullable {
		t.Errorf("got %+v, want the reference wrapped in allOf with its description", got)
	}
	if same := openapi.ApplyTags(ref, reflect.StructTag("").Get, false); same != ref {
		t.Error("a schema without tags was copied")
	}
}

func TestTyped(t *testing.T) {
	cases := []struct {
		kind, text string
		want       any
	}{
		{"integer", "3", int64(3)},
		{"integer", "3.5", 3.5},
		{"integer", "x", "x"},
		{"number", "2.5", 2.5},
		{"boolean", "true", true},
		{"boolean", "maybe", "maybe"},
		{"string", "7", "7"},
	}
	for _, c := range cases {
		if got := openapi.Typed(c.kind, c.text); got != c.want {
			t.Errorf("Typed(%q, %q) = %#v, want %#v", c.kind, c.text, got, c.want)
		}
	}
}

func TestPropertiesKeepTheirOrderThroughJSON(t *testing.T) {
	schema := &openapi.Schema{Type: "object"}
	schema.Properties.Set("zebra", &openapi.Schema{Type: "string"})
	schema.Properties.Set("apple", &openapi.Schema{Type: "integer"})
	schema.Properties.Set("zebra", &openapi.Schema{Type: "boolean"})

	body, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"type":"object","properties":{"zebra":{"type":"boolean"},"apple":{"type":"integer"}}}`; string(body) != want {
		t.Errorf("got %s, want %s", body, want)
	}

	var decoded openapi.Schema
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Properties) != 2 || decoded.Properties[0].Name != "zebra" || decoded.Properties.Get("apple").Type != "integer" {
		t.Errorf("decoded %+v", decoded.Properties)
	}
	if err := json.Unmarshal([]byte(`{"properties":[1]}`), &decoded); err == nil {
		t.Error("properties that aren't an object decoded")
	}
	if decoded.Properties.Get("missing") != nil {
		t.Error("Get found a missing property")
	}
}
