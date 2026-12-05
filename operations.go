package swagger

import (
	"fmt"
	"net/http"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

// Operation describes a route for the document, with Go types for its
// input and output whose schemas are derived by reflection:
//
//	doc.Describe(users.Store, swagger.Operation{
//		Summary:   "Create a user",
//		Tags:      []string{"users"},
//		Body:      users.StoreUser{},
//		Responses: map[int]swagger.Response{201: {Body: models.User{}}, 422: {}},
//	})
//
// A type is given as a value of it, such as models.User{}, as a
// reflect.Type, or as an *openapi.Schema written out. A named struct type
// becomes a component schema that the operation refers to.
type Operation struct {
	// Method is the method documented for a route that answers any method.
	Method      string
	OperationID string
	Summary     string
	Description string
	Tags        []string
	Deprecated  bool
	// Parameters are added to the path parameters the route's path declares,
	// replacing those of the same name and place.
	Parameters []openapi.Parameter
	// Query is a struct whose fields are the query parameters, named by
	// their query or json tags; a field tagged required:"true" is required.
	Query any
	// Body is the request body's type.
	Body any
	// BodyContentType is the request body's media type: application/json.
	BodyContentType string
	// Responses are keyed by status; 0 is the default response. A route
	// without any responds 200.
	Responses map[int]Response
	// Security is nil to use the document's requirements, and [NoSecurity]
	// to need none.
	Security []openapi.SecurityRequirement
	// Customize changes the operation once it's built.
	Customize func(op *openapi.Operation)
}

// NoSecurity is the requirements of an operation anyone may call.
var NoSecurity = []openapi.SecurityRequirement{}

// Response is one of an operation's responses.
type Response struct {
	// Description is the status's text, such as Created, unless set.
	Description string
	// Body is the response body's type, or nil for none.
	Body any
	// ContentType is the body's media type: application/json.
	ContentType string
	Headers     map[string]openapi.Header
}

// described is an operation and the route it describes: a route name, a
// METHOD /path pattern, or a handler's name.
type described struct {
	route string
	op    Operation
}

// Describe documents the route that route identifies:
//
//   - a route name, such as "users.store";
//   - a method and path, such as "POST /api/users", the path as it was
//     registered, with the API prefix;
//   - a handler, such as users.Store, which describes every route it
//     handles.
//
// Describing a route again replaces what was given before.
func (d *Documentation) Describe(route any, op Operation) {
	key := ""
	switch route := route.(type) {
	case string:
		key = route
		if method, path, ok := strings.Cut(route, " "); ok {
			key = strings.ToUpper(method) + " " + normalizePath(strings.TrimSpace(path))
		}
	case web.Handler:
		key = HandlerName(route)
	case func(*web.Request) *web.Response:
		key = HandlerName(route)
	default:
		panic(fmt.Sprintf("swagger: Describe takes a route name, a METHOD /path, or a handler, not %T", route))
	}
	d.operations = slices.DeleteFunc(d.operations, func(given described) bool { return given.route == key })
	d.operations = append(d.operations, described{route: key, op: op})
}

// HandlerName returns a handler's qualified name, such as
// app/handlers/users.Store, as the router records it.
func HandlerName(handler web.Handler) string {
	function := runtime.FuncForPC(reflect.ValueOf(handler).Pointer())
	if function == nil {
		return ""
	}

	return strings.TrimSuffix(unescapeSymbol(function.Name()), "-fm")
}

// unescapeSymbol undoes the escaping of dots and other bytes in the last
// element of a package path in a symbol's name.
func unescapeSymbol(name string) string {
	if !strings.Contains(name, "%") {
		return name
	}
	var out strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] == '%' && i+2 < len(name) {
			if b, err := strconv.ParseUint(name[i+1:i+3], 16, 8); err == nil {
				out.WriteByte(byte(b))
				i += 2

				continue
			}
		}
		out.WriteByte(name[i])
	}

	return out.String()
}

// find returns the description of a route, by its name, its method and
// path, or its handler, in that order.
func (d *Documentation) find(name, method, path, handler string) (Operation, bool) {
	for _, key := range []string{name, method + " " + path, handler} {
		if key == "" || key == " " {
			continue
		}
		for _, given := range d.operations {
			if given.route == key {
				return given.op, true
			}
		}
	}

	return Operation{}, false
}

// build returns the OpenAPI operation op describes, its types' schemas in
// schemas.
func (op Operation) build(schemas *openapi.Schemas) *openapi.Operation {
	built := &openapi.Operation{
		OperationID: op.OperationID,
		Summary:     op.Summary,
		Description: op.Description,
		Tags:        slices.Clone(op.Tags),
		Deprecated:  op.Deprecated,
		Security:    op.Security,
		Responses:   map[string]*openapi.Response{},
	}
	if op.Query != nil {
		built.Parameters = append(built.Parameters, queryParameters(op.Query, schemas)...)
	}
	for _, parameter := range op.Parameters {
		built.Parameters = setParameter(built.Parameters, parameter)
	}
	if op.Body != nil {
		built.RequestBody = &openapi.RequestBody{
			Required: true,
			Content:  map[string]openapi.MediaType{contentType(op.BodyContentType): {Schema: schemaOf(op.Body, schemas)}},
		}
	}
	for status, response := range op.Responses {
		key := "default"
		description := response.Description
		if status != 0 {
			key = strconv.Itoa(status)
			if description == "" {
				description = http.StatusText(status)
			}
		}
		if description == "" {
			description = "Response"
		}
		built.Responses[key] = &openapi.Response{Description: description, Headers: response.Headers}
		if response.Body != nil {
			built.Responses[key].Content = map[string]openapi.MediaType{
				contentType(response.ContentType): {Schema: schemaOf(response.Body, schemas)},
			}
		}
	}

	return built
}

func contentType(given string) string {
	if given == "" {
		return "application/json"
	}

	return given
}

// schemaOf returns the schema of a type given as a value, a reflect.Type,
// or a schema.
func schemaOf(value any, schemas *openapi.Schemas) *openapi.Schema {
	switch value := value.(type) {
	case *openapi.Schema:
		return value
	case openapi.Schema:
		return &value
	case reflect.Type:
		return schemas.For(value)
	}

	return schemas.For(reflect.TypeOf(value))
}

// queryParameters are a struct's fields as query parameters.
func queryParameters(query any, schemas *openapi.Schemas) []openapi.Parameter {
	t, ok := query.(reflect.Type)
	if !ok {
		t = reflect.TypeOf(query)
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	var parameters []openapi.Parameter
	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("query")
		if tag == "" {
			tag = field.Tag.Get("json")
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		schema := openapi.ApplyTags(schemas.For(field.Type), field.Tag.Get, false)
		description := schema.Description
		if schema.Ref == "" {
			plain := *schema
			plain.Description = ""
			schema = &plain
		}
		parameters = append(parameters, openapi.Parameter{
			Name:        name,
			In:          "query",
			Description: description,
			Required:    field.Tag.Get("required") == "true",
			Schema:      schema,
		})
	}

	return parameters
}

// setParameter replaces the parameter of the same name and place, or adds
// it.
func setParameter(parameters []openapi.Parameter, parameter openapi.Parameter) []openapi.Parameter {
	for i, given := range parameters {
		if given.Name == parameter.Name && given.In == parameter.In {
			parameters[i] = parameter

			return parameters
		}
	}

	return append(parameters, parameter)
}
