// Package openapi is the OpenAPI 3 document model that laravel-go-swagger
// generates, with JSON Schemas derived from Go types by reflection.
//
// The types follow the OpenAPI 3.0 and 3.1 specifications closely, so a
// processor may change any part of a generated document:
//
//	doc.Paths["/api/users"].Get.Summary = "List the users"
package openapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
)

// Version30 and Version31 are the OpenAPI versions a document may declare.
const (
	Version30 = "3.0.0"
	Version31 = "3.1.0"
)

// Document is an OpenAPI document.
type Document struct {
	OpenAPI      string                `json:"openapi"`
	Info         Info                  `json:"info"`
	Servers      []Server              `json:"servers,omitempty"`
	Paths        Paths                 `json:"paths"`
	Components   *Components           `json:"components,omitempty"`
	Security     []SecurityRequirement `json:"security,omitempty"`
	Tags         []Tag                 `json:"tags,omitempty"`
	ExternalDocs *ExternalDocs         `json:"externalDocs,omitempty"`
}

// Info is the API's metadata.
type Info struct {
	Title          string   `json:"title"`
	Description    string   `json:"description,omitempty"`
	TermsOfService string   `json:"termsOfService,omitempty"`
	Contact        *Contact `json:"contact,omitempty"`
	License        *License `json:"license,omitempty"`
	Version        string   `json:"version"`
}

// Contact is who to ask about the API.
type Contact struct {
	Name  string `json:"name,omitempty"`
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// License is the API's license.
type License struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Server is a base URL the API answers at.
type Server struct {
	URL         string                    `json:"url"`
	Description string                    `json:"description,omitempty"`
	Variables   map[string]ServerVariable `json:"variables,omitempty"`
}

// ServerVariable is a placeholder in a server's URL.
type ServerVariable struct {
	Enum        []string `json:"enum,omitempty"`
	Default     string   `json:"default"`
	Description string   `json:"description,omitempty"`
}

// Tag groups operations in Swagger UI.
type Tag struct {
	Name         string        `json:"name"`
	Description  string        `json:"description,omitempty"`
	ExternalDocs *ExternalDocs `json:"externalDocs,omitempty"`
}

// ExternalDocs links to documentation elsewhere.
type ExternalDocs struct {
	Description string `json:"description,omitempty"`
	URL         string `json:"url"`
}

// Paths maps each path, such as /api/users/{user}, to its operations.
type Paths map[string]*PathItem

// PathItem is the operations of one path.
type PathItem struct {
	Summary     string      `json:"summary,omitempty"`
	Description string      `json:"description,omitempty"`
	Get         *Operation  `json:"get,omitempty"`
	Put         *Operation  `json:"put,omitempty"`
	Post        *Operation  `json:"post,omitempty"`
	Delete      *Operation  `json:"delete,omitempty"`
	Options     *Operation  `json:"options,omitempty"`
	Head        *Operation  `json:"head,omitempty"`
	Patch       *Operation  `json:"patch,omitempty"`
	Trace       *Operation  `json:"trace,omitempty"`
	Parameters  []Parameter `json:"parameters,omitempty"`
}

// field returns where the operation for method lives, or nil for a method
// OpenAPI doesn't describe.
func (p *PathItem) field(method string) **Operation {
	switch strings.ToUpper(method) {
	case http.MethodGet:
		return &p.Get
	case http.MethodPut:
		return &p.Put
	case http.MethodPost:
		return &p.Post
	case http.MethodDelete:
		return &p.Delete
	case http.MethodOptions:
		return &p.Options
	case http.MethodHead:
		return &p.Head
	case http.MethodPatch:
		return &p.Patch
	case http.MethodTrace:
		return &p.Trace
	}

	return nil
}

// Operation returns the operation for method, such as GET, or nil.
func (p *PathItem) Operation(method string) *Operation {
	if field := p.field(method); field != nil {
		return *field
	}

	return nil
}

// SetOperation sets the operation for method, and reports false for a
// method OpenAPI doesn't describe, such as CONNECT.
func (p *PathItem) SetOperation(method string, op *Operation) bool {
	field := p.field(method)
	if field == nil {
		return false
	}
	*field = op

	return true
}

// Methods are the HTTP methods a path item may describe, in the order
// OpenAPI lists them.
var Methods = []string{
	http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete,
	http.MethodOptions, http.MethodHead, http.MethodPatch, http.MethodTrace,
}

// Operation is one method of a path.
type Operation struct {
	Tags         []string             `json:"tags,omitempty"`
	Summary      string               `json:"summary,omitempty"`
	Description  string               `json:"description,omitempty"`
	ExternalDocs *ExternalDocs        `json:"externalDocs,omitempty"`
	OperationID  string               `json:"operationId,omitempty"`
	Parameters   []Parameter          `json:"parameters,omitempty"`
	RequestBody  *RequestBody         `json:"requestBody,omitempty"`
	Responses    map[string]*Response `json:"responses"`
	Deprecated   bool                 `json:"deprecated,omitempty"`
	// Security is nil to use the document's, and empty to need none.
	Security []SecurityRequirement `json:"security,omitzero"`
	Servers  []Server              `json:"servers,omitempty"`
}

// Parameter is a path, query, header, or cookie parameter.
type Parameter struct {
	Ref         string  `json:"$ref,omitempty"`
	Name        string  `json:"name,omitempty"`
	In          string  `json:"in,omitempty"`
	Description string  `json:"description,omitempty"`
	Required    bool    `json:"required,omitempty"`
	Deprecated  bool    `json:"deprecated,omitempty"`
	Schema      *Schema `json:"schema,omitempty"`
	Example     any     `json:"example,omitempty"`
}

// RequestBody is what an operation accepts.
type RequestBody struct {
	Description string               `json:"description,omitempty"`
	Content     map[string]MediaType `json:"content"`
	Required    bool                 `json:"required,omitempty"`
}

// MediaType is the schema of one content type.
type MediaType struct {
	Schema  *Schema `json:"schema,omitempty"`
	Example any     `json:"example,omitempty"`
}

// Response is one of an operation's responses.
type Response struct {
	Description string               `json:"description"`
	Headers     map[string]Header    `json:"headers,omitempty"`
	Content     map[string]MediaType `json:"content,omitempty"`
}

// Header is a response header.
type Header struct {
	Description string  `json:"description,omitempty"`
	Schema      *Schema `json:"schema,omitempty"`
}

// Components are the document's reusable parts.
type Components struct {
	Schemas         map[string]*Schema         `json:"schemas,omitempty"`
	Responses       map[string]*Response       `json:"responses,omitempty"`
	Parameters      map[string]*Parameter      `json:"parameters,omitempty"`
	RequestBodies   map[string]*RequestBody    `json:"requestBodies,omitempty"`
	SecuritySchemes map[string]*SecurityScheme `json:"securitySchemes,omitempty"`
}

// SecurityScheme is a way to authenticate: apiKey, http, oauth2, or
// openIdConnect.
type SecurityScheme struct {
	Type             string      `json:"type"`
	Description      string      `json:"description,omitempty"`
	Name             string      `json:"name,omitempty"`
	In               string      `json:"in,omitempty"`
	Scheme           string      `json:"scheme,omitempty"`
	BearerFormat     string      `json:"bearerFormat,omitempty"`
	Flows            *OAuthFlows `json:"flows,omitempty"`
	OpenIDConnectURL string      `json:"openIdConnectUrl,omitempty"`
}

// OAuthFlows are the OAuth 2 flows a scheme supports.
type OAuthFlows struct {
	Implicit          *OAuthFlow `json:"implicit,omitempty"`
	Password          *OAuthFlow `json:"password,omitempty"`
	ClientCredentials *OAuthFlow `json:"clientCredentials,omitempty"`
	AuthorizationCode *OAuthFlow `json:"authorizationCode,omitempty"`
}

// OAuthFlow is one OAuth 2 flow.
type OAuthFlow struct {
	AuthorizationURL string            `json:"authorizationUrl,omitempty"`
	TokenURL         string            `json:"tokenUrl,omitempty"`
	RefreshURL       string            `json:"refreshUrl,omitempty"`
	Scopes           map[string]string `json:"scopes"`
}

// SecurityRequirement maps the schemes a request must satisfy together to
// the scopes each needs.
type SecurityRequirement map[string][]string

// AddSchema adds a schema to the components under name.
func (d *Document) AddSchema(name string, schema *Schema) {
	d.components()
	if d.Components.Schemas == nil {
		d.Components.Schemas = map[string]*Schema{}
	}
	d.Components.Schemas[name] = schema
}

// AddSecurityScheme adds a security scheme to the components under name,
// replacing one there.
func (d *Document) AddSecurityScheme(name string, scheme *SecurityScheme) {
	d.components()
	if d.Components.SecuritySchemes == nil {
		d.Components.SecuritySchemes = map[string]*SecurityScheme{}
	}
	d.Components.SecuritySchemes[name] = scheme
}

func (d *Document) components() {
	if d.Components == nil {
		d.Components = &Components{}
	}
}

// JSON returns the document as indented JSON, without escaping slashes or
// HTML characters, as L5-Swagger writes it.
func (d *Document) JSON() ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "    ")
	if err := encoder.Encode(d); err != nil {
		return nil, err
	}
	body := buf.Bytes()
	if strings.HasPrefix(d.OpenAPI, "3.1") {
		var err error
		if body, err = to31(body); err != nil {
			return nil, err
		}
	}

	return bytes.TrimRight(body, "\n"), nil
}
