package swagger_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	swagger "github.com/reusserdesign/laravel-go-swagger"
)

// annotated writes files into a module of their own and builds the default
// documentation from their annotations.
func annotated(t *testing.T, files map[string]string, configure ...func(doc *swagger.Documentation)) (map[string]any, error) {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/notes\n\ngo 1.27\n"
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.Paths.Annotations = []string{dir}
		doc.ScanOptions.Routes = nil
		for _, change := range configure {
			change(doc)
		}
	})
	spec, err := swagger.From(client.Context()).Build(client.Context(), "default")
	if err != nil {
		return nil, err
	}
	body, err := spec.JSON()
	if err != nil {
		t.Fatal(err)
	}

	return document(t, body), nil
}

func TestGeneralAnnotations(t *testing.T) {
	doc, err := annotated(t, map[string]string{"main.go": `// @title Notes
// @version 1
// @description Line one.
// @description Line two.
// @termsOfService https://notes.test/terms
// @contact.url https://notes.test
// @license.name MIT
// @license.url https://opensource.org/license/mit
// @host notes.test
// @BasePath /api
// @schemes https http
// @externalDocs.url https://notes.test/docs
// @externalDocs.description More
// @tag.name notes
// @tag.docs.url https://notes.test/notes
// @tag.docs.description About notes
// @securityDefinitions.basic Basic
// @securityDefinitions.bearer Bearer
// @bearerFormat JWT
// @securityDefinitions.oauth2.password Password
// @tokenUrl https://notes.test/oauth/token
// @refreshUrl https://notes.test/oauth/refresh
// @scope.Notes:Write Write notes
// @securityDefinitions.oauth2.implicit Implicit
// @authorizationUrl https://notes.test/oauth/authorize
// @securityDefinitions.oauth2.application Machines
// @tokenUrl https://notes.test/oauth/token
// @securityDefinitions.unknown Ignored
// @Security Bearer && Basic
package main

func main() {}
`, "other.go": `package main

// @host other.test
`})
	if err != nil {
		t.Fatal(err)
	}

	info := at(t, doc, "info").(map[string]any)
	want := map[string]any{
		"title": "Notes", "version": "1", "description": "Line one.\nLine two.", "termsOfService": "https://notes.test/terms",
		"contact": map[string]any{"url": "https://notes.test"},
		"license": map[string]any{"name": "MIT", "url": "https://opensource.org/license/mit"},
	}
	if !reflect.DeepEqual(info, want) {
		t.Errorf("info: got %v", info)
	}
	var urls []string
	for _, server := range at(t, doc, "servers").([]any) {
		urls = append(urls, at(t, server, "url").(string))
	}
	if got := strings.Join(urls, " "); got != "https://notes.test/api http://notes.test/api //other.test" {
		t.Errorf("servers: got %s", got)
	}
	if got := at(t, doc, "externalDocs"); !reflect.DeepEqual(got, map[string]any{"url": "https://notes.test/docs", "description": "More"}) {
		t.Errorf("externalDocs: got %v", got)
	}
	if got := at(t, doc, "tags").([]any)[0]; !reflect.DeepEqual(got, map[string]any{"name": "notes", "externalDocs": map[string]any{"url": "https://notes.test/notes", "description": "About notes"}}) {
		t.Errorf("tags: got %v", got)
	}

	schemes := at(t, doc, "components", "securitySchemes").(map[string]any)
	wantSchemes := map[string]any{
		"Basic":  map[string]any{"type": "http", "scheme": "basic"},
		"Bearer": map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"},
		"Password": map[string]any{"type": "oauth2", "flows": map[string]any{"password": map[string]any{
			"tokenUrl": "https://notes.test/oauth/token", "refreshUrl": "https://notes.test/oauth/refresh", "scopes": map[string]any{"Notes:Write": "Write notes"},
		}}},
		"Implicit": map[string]any{"type": "oauth2", "flows": map[string]any{"implicit": map[string]any{"authorizationUrl": "https://notes.test/oauth/authorize", "scopes": map[string]any{}}}},
		"Machines": map[string]any{"type": "oauth2", "flows": map[string]any{"clientCredentials": map[string]any{"tokenUrl": "https://notes.test/oauth/token", "scopes": map[string]any{}}}},
	}
	if !reflect.DeepEqual(schemes, wantSchemes) {
		t.Errorf("security schemes: got %v", schemes)
	}
	if got := at(t, doc, "security"); !reflect.DeepEqual(got, []any{map[string]any{"Bearer": []any{}, "Basic": []any{}}}) {
		t.Errorf("security: got %v", got)
	}
}

func TestOperationAnnotations(t *testing.T) {
	doc, err := annotated(t, map[string]string{
		"notes/notes.go": `package notes

import (
	"time"

	m "example.com/notes/models"
)

// Note is a note.
type Note struct {
	ID      int64            ` + "`json:\"id\"`" + `
	Body    string           ` + "`json:\"body\"`" + ` // The note's text
	Author  *m.Author        ` + "`json:\"author\"`" + `
	Labels  map[string]Label ` + "`json:\"labels,omitempty\"`" + `
	Raw     []byte           ` + "`json:\"raw\"`" + `
	At      time.Time        ` + "`json:\"at\"`" + `
	Count   int              ` + "`json:\"count,string\"`" + `
	Skip    string           ` + "`json:\"-\"`" + `
	Inline  struct{ A bool } ` + "`json:\"inline\"`" + `
	Parent  *Note            ` + "`json:\"parent\"`" + `
	Page    Page[Note]       ` + "`json:\"page\"`" + `
	Anything any             ` + "`json:\"anything\"`" + `
	Tags    []string
	m.Stamps
	*Extra
	hidden  string
}

// Label is a label's color.
type Label string

type Page[T any] struct {
	Items []T ` + "`json:\"items\"`" + `
}

type Extra struct {
	Pinned bool ` + "`json:\"pinned\"`" + `
}

// @Summary Upload an attachment
// @Description First line.
// @Description Second line.
// @ID uploadAttachment
// @Tags notes, files
// @Accept mpfd
// @Produce json, xml
// @Param note path int true "The note" minimum(1)
// @Param file formData file true "The file"
// @Param caption formData string false "A caption" maxlength(80)
// @Param X-Trace header string false "Tracing" format(uuid) example(abc)
// @Param session cookie string false "Session"
// @Param kinds query []string false "Kinds" Enums(a, b)
// @Success 200,201 {object} Note
// @Success 204 "Nothing"
// @Failure default {object} m.Problem "Problem"
// @Response 418 {string} string "Teapot"
// @Header all {string} X-Request-Id "The request"
// @Security Token[read]
// @Security Basic
// @Router /api/notes/{note}/attachments [post]
// @Router /api/notes/{note}/files [put]

// @Summary Fill in a form
// @Accept x-www-form-urlencoded
// @Param title formData string true "Title"
// @Param list query object false "Anything"
// @Param names body []string true "Names"
// @Success 200 {array} map[string]int
// @Success 202 {file} file
// @Router /api/forms [post]
`,
		"models/models.go": `package models

// Author wrote a note.
type Author struct {
	Name string ` + "`json:\"name\" example:\"Ann\"`" + `
}

// Stamps are times.
type Stamps struct {
	Created string ` + "`json:\"created\"`" + `
}

// Problem is an error.
type Problem struct {
	Title string ` + "`json:\"title\"`" + `
}
`,
		"notes/notes_test.go": "package notes\n\n// @Summary From a test\n// @Router /api/tests [get]\n",
		"vendor/x/x.go":       "package x\n\n// @Summary Vendored\n// @Router /api/vendored [get]\n",
		"excluded/x.go":       "package x\n\n// @Summary Excluded\n// @Router /api/excluded [get]\n",
	}, func(doc *swagger.Documentation) { doc.Paths.Excludes = []string{"excluded"} })
	if err != nil {
		t.Fatal(err)
	}

	paths := at(t, doc, "paths").(map[string]any)
	for _, missing := range []string{"/api/tests", "/api/vendored", "/api/excluded"} {
		if _, ok := paths[missing]; ok {
			t.Errorf("%s was read", missing)
		}
	}

	upload := at(t, doc, "paths", "/api/notes/{note}/attachments", "post")
	if at(t, upload, "operationId") != "uploadAttachment" || at(t, upload, "description") != "First line.\nSecond line." ||
		!reflect.DeepEqual(at(t, upload, "tags"), []any{"notes", "files"}) {
		t.Errorf("upload: got %v", upload)
	}
	if put := at(t, doc, "paths", "/api/notes/{note}/files", "put", "summary"); put != "Upload an attachment" {
		t.Errorf("a second @Router: got %v", put)
	}
	parameters := at(t, upload, "parameters").([]any)
	if len(parameters) != 4 {
		t.Fatalf("parameters: got %v", parameters)
	}
	if note := parameters[0]; at(t, note, "in") != "path" || at(t, note, "schema", "minimum") != 1.0 {
		t.Errorf("the path parameter: got %v", note)
	}
	if trace := parameters[1]; at(t, trace, "in") != "header" || at(t, trace, "schema", "format") != "uuid" || at(t, trace, "schema", "example") != "abc" {
		t.Errorf("the header: got %v", trace)
	}
	if kinds := parameters[3]; !reflect.DeepEqual(at(t, kinds, "schema", "items", "enum"), []any{"a", "b"}) {
		t.Errorf("the query list: got %v", kinds)
	}
	form := at(t, upload, "requestBody", "content", "multipart/form-data", "schema")
	if !reflect.DeepEqual(at(t, form, "properties", "file"), map[string]any{"type": "string", "format": "binary", "description": "The file"}) ||
		at(t, form, "properties", "caption", "maxLength") != 80.0 || !reflect.DeepEqual(at(t, form, "required"), []any{"file"}) {
		t.Errorf("the form: got %v", form)
	}
	responses := at(t, upload, "responses").(map[string]any)
	for _, code := range []string{"200", "201"} {
		for _, mime := range []string{"application/json", "application/xml"} {
			if got := at(t, responses, code, "content", mime, "schema", "$ref"); got != "#/components/schemas/Note" {
				t.Errorf("%s %s: got %v", code, mime, got)
			}
		}
	}
	if got := at(t, responses, "204"); !reflect.DeepEqual(got, map[string]any{"description": "Nothing", "headers": map[string]any{"X-Request-Id": map[string]any{"description": "The request", "schema": map[string]any{"type": "string"}}}}) {
		t.Errorf("204: got %v", got)
	}
	if got := at(t, responses, "default", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/Problem" {
		t.Errorf("default: got %v", got)
	}
	if got := at(t, responses, "418", "content", "application/json", "schema", "type"); got != "string" {
		t.Errorf("418: got %v", got)
	}
	if got := at(t, upload, "security"); !reflect.DeepEqual(got, []any{map[string]any{"Token": []any{"read"}}, map[string]any{"Basic": []any{}}}) {
		t.Errorf("security: got %v", got)
	}

	note := at(t, doc, "components", "schemas", "Note").(map[string]any)
	if note["description"] != "Note is a note." {
		t.Errorf("Note's description: got %v", note["description"])
	}
	properties := note["properties"].(map[string]any)
	checks := map[string]any{
		"id":       map[string]any{"type": "integer", "format": "int64"},
		"body":     map[string]any{"type": "string", "description": "The note's text"},
		"author":   map[string]any{"$ref": "#/components/schemas/Author"},
		"labels":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
		"raw":      map[string]any{"type": "string", "format": "byte"},
		"at":       map[string]any{"type": "string", "format": "date-time"},
		"count":    map[string]any{"type": "string"},
		"inline":   map[string]any{"type": "object", "properties": map[string]any{"A": map[string]any{"type": "boolean"}}, "required": []any{"A"}},
		"parent":   map[string]any{"$ref": "#/components/schemas/Note"},
		"page":     map[string]any{"$ref": "#/components/schemas/Page"},
		"anything": map[string]any{},
		"Tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"created":  map[string]any{"type": "string"},
		"pinned":   map[string]any{"type": "boolean"},
	}
	for name, want := range checks {
		if got := properties[name]; !reflect.DeepEqual(got, want) {
			t.Errorf("Note.%s: got %v, want %v", name, got, want)
		}
	}
	for _, missing := range []string{"Skip", "-", "hidden"} {
		if _, ok := properties[missing]; ok {
			t.Errorf("Note has %s", missing)
		}
	}
	if got := at(t, doc, "components", "schemas", "Author", "properties", "name", "example"); got != "Ann" {
		t.Errorf("Author: got %v", got)
	}

	forms := at(t, doc, "paths", "/api/forms", "post")
	if got := at(t, forms, "requestBody", "content", "application/x-www-form-urlencoded", "schema", "items", "type"); got != "string" {
		t.Errorf("a body after a form replaces it: got %v", got)
	}
	if got := at(t, forms, "responses", "200", "content", "application/json", "schema", "items", "additionalProperties", "type"); got != "integer" {
		t.Errorf("an array of maps: got %v", got)
	}
	if got := at(t, forms, "responses", "202", "content", "application/json", "schema", "format"); got != "binary" {
		t.Errorf("a file: got %v", got)
	}
}

func TestAnnotationMistakes(t *testing.T) {
	cases := map[string]string{
		"no router":       "package x\n\n// @Summary Lost\n",
		"short param":     "package x\n\n// @Param id path\n// @Router /x [get]\n",
		"required":        "package x\n\n// @Param id path int maybe\n// @Router /x [get]\n",
		"place":           "package x\n\n// @Param id somewhere int true\n// @Router /x [get]\n",
		"status":          "package x\n\n// @Success ok {object} X\n// @Router /x [get]\n",
		"short router":    "package x\n\n// @Router /x\n",
		"short header":    "package x\n\n// @Success 200\n// @Header 200 X\n// @Router /x [get]\n",
		"empty response":  "package x\n\n// @Success\n// @Router /x [get]\n",
		"broken go":       "package x\n\nfunc {",
		"annotations dir": "",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"x.go": body}
			var configure []func(*swagger.Documentation)
			if name == "annotations dir" {
				configure = append(configure, func(doc *swagger.Documentation) {
					doc.Paths.Annotations = append(doc.Paths.Annotations, filepath.Join(doc.Paths.Annotations[0], "go.mod"))
				})
				files["x.go"] = "package x\n"
			}
			if _, err := annotated(t, files, configure...); err == nil {
				t.Error("the mistake wasn't reported")
			}
		})
	}
}

func TestAnnotationPatternsAndMissingDirectories(t *testing.T) {
	doc, err := annotated(t, map[string]string{
		"api.go":   "package x\n\n// @Summary Read\n// @Router /api/read [get]\n",
		"other.go": "package x\n\n// @Summary Skipped\n// @Router /api/skipped [get]\n",
	}, func(doc *swagger.Documentation) {
		doc.ScanOptions.Pattern = "api*.go"
		doc.Paths.Annotations = append(doc.Paths.Annotations, filepath.Join(doc.Paths.Annotations[0], "missing"))
		doc.ScanOptions.Exclude = []string{"nothing"}
	})
	if err != nil {
		t.Fatal(err)
	}
	paths := at(t, doc, "paths").(map[string]any)
	if _, ok := paths["/api/read"]; !ok || len(paths) != 1 {
		t.Errorf("got %v", paths)
	}
}
