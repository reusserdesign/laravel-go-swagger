package openapi_test

import (
	"strings"
	"testing"

	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

func TestPathItemOperations(t *testing.T) {
	item := &openapi.PathItem{}
	for _, method := range openapi.Methods {
		op := &openapi.Operation{Summary: method}
		if !item.SetOperation(strings.ToLower(method), op) {
			t.Fatalf("%s wasn't set", method)
		}
		if item.Operation(method) != op {
			t.Errorf("%s: got another operation", method)
		}
	}
	if item.SetOperation("CONNECT", &openapi.Operation{}) || item.Operation("CONNECT") != nil {
		t.Error("CONNECT was described")
	}
}

func TestJSONKeepsSlashesAndHTML(t *testing.T) {
	doc := &openapi.Document{
		OpenAPI: openapi.Version30,
		Info:    openapi.Info{Title: "<Shop> & co", Version: "1"},
		Paths: openapi.Paths{"/api/users": {Get: &openapi.Operation{
			Responses: map[string]*openapi.Response{"200": {Description: "OK"}},
			Security:  []openapi.SecurityRequirement{},
		}}},
	}
	body, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"title": "<Shop> & co"`, `"/api/users": {`, `"security": []`, "\n    \"info\""} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the JSON doesn't contain %q:\n%s", want, body)
		}
	}
	if strings.HasSuffix(string(body), "\n") {
		t.Error("the JSON ends with a line break")
	}
}

func TestVersion31WritesNullAsAType(t *testing.T) {
	doc := &openapi.Document{OpenAPI: openapi.Version31, Info: openapi.Info{Title: "T", Version: "1"}, Paths: openapi.Paths{}}
	note := &openapi.Schema{Type: "string", Nullable: true}
	user := &openapi.Schema{Type: "object"}
	user.Properties.Set("note", note)
	user.Properties.Set("nullable", &openapi.Schema{Type: "boolean"})
	doc.AddSchema("User", user)
	doc.AddSecurityScheme("Token", &openapi.SecurityScheme{Type: "apiKey", Name: "Authorization", In: "header"})

	body, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	if !strings.Contains(got, "\"type\": [\n") || !strings.Contains(got, `"null"`) {
		t.Errorf("a nullable string isn't [string, null]:\n%s", got)
	}
	if strings.Contains(got, `"nullable": true`) {
		t.Errorf("3.1 kept nullable:\n%s", got)
	}
	if !strings.Contains(got, `"nullable": {`) {
		t.Errorf("a property called nullable was removed:\n%s", got)
	}
	if strings.Index(got, `"note"`) > strings.Index(got, `"nullable": {`) {
		t.Errorf("the properties were reordered:\n%s", got)
	}
}

func TestYAML(t *testing.T) {
	body := `{
		"openapi": "3.0.0",
		"paths": {"/api/users/{user}": {"get": {"responses": {"200": {"description": "OK: yes"}}}}},
		"servers": [{"url": "http://x.test", "description": "x"}, "plain"],
		"empty": {}, "none": [], "null": null, "yes": true, "n": 1.5, "nested": [[1, 2], []],
		"multi": "line one\nline two", "unicode": "café"
	}`
	got, err := openapi.YAML([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := `openapi: "3.0.0"
paths:
  "/api/users/{user}":
    get:
      responses:
        "200":
          description: "OK: yes"
servers:
  - url: "http://x.test"
    description: "x"
  - "plain"
empty: {}
none: []
"null": null
"yes": true
"n": 1.5
nested:
  -
    - 1
    - 2
  - []
multi: "line one\nline two"
unicode: "café"
`
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	if _, err := openapi.YAML([]byte(`{"a": 1} {}`)); err == nil {
		t.Error("trailing data converted")
	}
	if _, err := openapi.YAML([]byte(`{"a": `)); err == nil {
		t.Error("broken JSON converted")
	}

	doc := &openapi.Document{OpenAPI: "3.0.0", Info: openapi.Info{Title: "T", Version: "1"}, Paths: openapi.Paths{}}
	yaml, err := doc.YAML()
	if err != nil || !strings.HasPrefix(string(yaml), "openapi: \"3.0.0\"\ninfo:\n  title: \"T\"\n") {
		t.Errorf("Document.YAML: got %q, %v", yaml, err)
	}
}
