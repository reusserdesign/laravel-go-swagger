package swagger

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

// ErrUnknownDocumentation is returned for a documentation that isn't
// configured.
var ErrUnknownDocumentation = errors.New("swagger: documentation config not found")

// Build returns the document of the documentation called name: the routes
// the router knows, described by annotations and [Documentation.Describe],
// with the security definitions and processors applied. It writes nothing.
func (d *Docs) Build(ctx context.Context, name string) (*openapi.Document, error) {
	doc := d.config.Documentation(name)
	if doc == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownDocumentation, name)
	}

	schemas := openapi.NewSchemas()
	spec := &openapi.Document{
		OpenAPI: doc.ScanOptions.OpenAPISpecVersion,
		Info:    doc.Info,
		Paths:   openapi.Paths{},
	}

	exclude := doc.ScanOptions.Exclude
	if len(exclude) == 0 {
		exclude = doc.Paths.Excludes
	}
	found, err := newScanner(schemas, doc.Constants).scan(d.resolve(doc.Paths.Annotations), exclude, cmp.Or(doc.ScanOptions.Pattern, "*.go"))
	if err != nil {
		return nil, err
	}
	fillInfo(&spec.Info, found.info)
	spec.Info.Title = cmp.Or(spec.Info.Title, d.appName, "API")
	spec.Info.Version = cmp.Or(spec.Info.Version, "1.0.0")
	spec.ExternalDocs = found.externalDocs

	d.addRoutes(spec, doc, found, schemas)
	for _, annotated := range found.operations {
		if annotated.used {
			continue
		}
		for _, route := range annotated.routes {
			addOperation(spec, route[0], route[1], clone(annotated.op))
		}
	}

	spec.Servers = slices.Concat(found.servers, doc.Servers)
	if doc.Paths.Base != "" {
		spec.Servers = append(spec.Servers, openapi.Server{URL: doc.Paths.Base})
	}
	spec.Tags = mergeTags(found.tags, doc.Tags)
	spec.Security = found.security
	for name, scheme := range found.schemes {
		spec.AddSecurityScheme(name, scheme)
	}
	components := schemas.Components()
	for _, name := range slices.Sorted(maps.Keys(components)) {
		spec.AddSchema(name, components[name])
	}

	for _, process := range doc.ScanOptions.Processors {
		if err := process(ctx, spec); err != nil {
			return nil, err
		}
	}

	// As SecurityDefinitions does, after the build: the configured schemes
	// replace those of the same names, and requirements are added.
	for name, scheme := range doc.SecurityDefinitions.SecuritySchemes {
		spec.AddSecurityScheme(name, scheme)
	}
	for _, requirement := range doc.SecurityDefinitions.Security {
		if len(requirement) > 0 {
			spec.Security = append(spec.Security, requirement)
		}
	}

	return spec, nil
}

// Generate builds the documentation called name and writes it to its JSON
// file, and to its YAML file when GenerateYAMLCopy is set, as
// l5-swagger:generate does.
func (d *Docs) Generate(ctx context.Context, name string) error {
	doc := d.config.Documentation(name)
	if doc == nil {
		return fmt.Errorf("%w: %s", ErrUnknownDocumentation, name)
	}
	spec, err := d.Build(ctx, name)
	if err != nil {
		return err
	}
	body, err := spec.JSON()
	if err != nil {
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	dir := d.docsDir(doc)
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return fmt.Errorf("swagger: documentation storage %s isn't a directory", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("swagger: documentation storage directory could not be created: %w", err)
	}
	if err := writeFile(filepath.Join(dir, doc.Paths.DocsJSON), body); err != nil {
		return err
	}
	if doc.GenerateYAMLCopy {
		yaml, err := openapi.YAML(body)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, doc.Paths.DocsYAML), yaml); err != nil {
			return err
		}
	}

	return nil
}

// writeFile replaces a file through a temporary one, so a request never
// reads half a document.
func writeFile(path string, body []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("swagger: documentation storage directory is not writable: %w", err)
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(body); err != nil {
		temp.Close()

		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(temp.Name(), 0o644); err != nil {
		return err
	}

	return os.Rename(temp.Name(), path)
}

// resolve makes paths relative to the base path absolute.
func (d *Docs) resolve(paths []string) []string {
	resolved := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(d.basePath, path)
		}
		resolved = append(resolved, path)
	}

	return resolved
}

func (d *Docs) docsDir(doc *Documentation) string {
	return d.resolve([]string{doc.Paths.Docs})[0]
}

func fillInfo(info *openapi.Info, from openapi.Info) {
	info.Title = cmp.Or(info.Title, from.Title)
	info.Version = cmp.Or(info.Version, from.Version)
	info.Description = cmp.Or(info.Description, from.Description)
	info.TermsOfService = cmp.Or(info.TermsOfService, from.TermsOfService)
	if info.Contact == nil {
		info.Contact = from.Contact
	}
	if info.License == nil {
		info.License = from.License
	}
}

func mergeTags(sets ...[]openapi.Tag) []openapi.Tag {
	var tags []openapi.Tag
	for _, set := range sets {
		for _, tag := range set {
			if i := slices.IndexFunc(tags, func(given openapi.Tag) bool { return given.Name == tag.Name }); i >= 0 {
				tags[i] = tag
			} else {
				tags = append(tags, tag)
			}
		}
	}

	return tags
}

// addRoutes documents the routes the router knows that are described,
// annotated, or under one of ScanOptions.Routes.
func (d *Docs) addRoutes(spec *openapi.Document, doc *Documentation, found *annotations, schemas *openapi.Schemas) {
	if d.routes == nil {
		return
	}
	for _, route := range d.routes() {
		if strings.HasPrefix(route.Name, "l5-swagger.") || strings.Contains(route.URI, "{fallback...}") {
			continue
		}
		path := normalizePath(route.URI)
		methods := slices.DeleteFunc(slices.Clone(route.Methods), func(method string) bool {
			return method == http.MethodHead && slices.Contains(route.Methods, http.MethodGet)
		})
		anyMethod := len(methods) == 0
		if anyMethod {
			methods = []string{""}
		}

		for _, method := range methods {
			op := d.routeOperation(route, method, path, len(methods) > 1, doc, found, schemas)
			if op == nil {
				continue
			}
			addOperation(spec, op.method, path, op.op)
		}
	}
}

type routeOp struct {
	method string
	op     *openapi.Operation
}

// routeOperation returns the operation of one method of a route, or nil
// when it isn't documented.
func (d *Docs) routeOperation(route web.Route, method, path string, several bool, doc *Documentation, found *annotations, schemas *openapi.Schemas) *routeOp {
	described, isDescribed := doc.find(route.Name, method, path, route.Handler)
	if method == "" {
		// A route for any method is documented for the method its
		// description or annotation names.
		method = strings.ToUpper(described.Method)
	}

	var annotated *annotatedOperation
	for _, candidate := range found.operations {
		if route.Handler != "" && candidate.handler == route.Handler {
			annotated = candidate

			break
		}
		if slices.ContainsFunc(candidate.routes, func(given [2]string) bool {
			return given[1] == path && (given[0] == method || method == "")
		}) {
			annotated = candidate

			break
		}
	}
	if method == "" && annotated != nil && len(annotated.routes) > 0 {
		method = annotated.routes[0][0]
	}
	if method == "" {
		return nil
	}
	if !isDescribed && annotated == nil && !d.included(doc, path) {
		return nil
	}

	op := &openapi.Operation{Responses: map[string]*openapi.Response{}}
	if annotated != nil {
		annotated.used = true
		op = clone(annotated.op)
	}
	if isDescribed {
		overlay(op, described.build(schemas))
	}
	if op.OperationID == "" && route.Name != "" {
		op.OperationID = route.Name
		if several {
			op.OperationID += "." + strings.ToLower(method)
		}
	}
	if isDescribed && described.Customize != nil {
		described.Customize(op)
	}

	return &routeOp{method: method, op: op}
}

func (d *Docs) included(doc *Documentation, path string) bool {
	return slices.ContainsFunc(doc.ScanOptions.Routes, func(prefix string) bool {
		prefix = "/" + strings.Trim(prefix, "/")

		return prefix == "/" || path == prefix || strings.HasPrefix(path, prefix+"/")
	})
}

// overlay copies what a description sets onto an annotated operation.
func overlay(op, described *openapi.Operation) {
	op.OperationID = cmp.Or(described.OperationID, op.OperationID)
	op.Summary = cmp.Or(described.Summary, op.Summary)
	op.Description = cmp.Or(described.Description, op.Description)
	if len(described.Tags) > 0 {
		op.Tags = described.Tags
	}
	op.Deprecated = op.Deprecated || described.Deprecated
	for _, parameter := range described.Parameters {
		op.Parameters = setParameter(op.Parameters, parameter)
	}
	if described.RequestBody != nil {
		op.RequestBody = described.RequestBody
	}
	maps.Copy(op.Responses, described.Responses)
	if described.Security != nil {
		op.Security = described.Security
	}
}

var pathParameter = regexp.MustCompile(`\{([A-Za-z0-9_]+)[^}]*\}`)

// normalizePath writes a route's path as OpenAPI does: {page?}, {path...}
// and {post:slug} become {page}, {path} and {post}.
func normalizePath(path string) string {
	path = "/" + strings.Trim(path, "/")

	return pathParameter.ReplaceAllString(path, "{$1}")
}

// addOperation adds op to the document, with the path parameters its path
// declares and a response when it has none.
func addOperation(spec *openapi.Document, method, path string, op *openapi.Operation) {
	item := spec.Paths[path]
	if item == nil {
		item = &openapi.PathItem{}
	}

	var declared []openapi.Parameter
	for _, match := range pathParameter.FindAllStringSubmatch(path, -1) {
		parameter := openapi.Parameter{Name: match[1], In: "path", Required: true, Schema: &openapi.Schema{Type: "string"}}
		if i := slices.IndexFunc(op.Parameters, func(given openapi.Parameter) bool {
			return given.Name == match[1] && given.In == "path"
		}); i >= 0 {
			parameter = op.Parameters[i]
			parameter.Required = true
		}
		declared = append(declared, parameter)
	}
	others := slices.DeleteFunc(slices.Clone(op.Parameters), func(given openapi.Parameter) bool { return given.In == "path" })
	op.Parameters = slices.Concat(declared, others)
	if len(op.Responses) == 0 {
		op.Responses = map[string]*openapi.Response{"200": {Description: "OK"}}
	}
	if item.SetOperation(method, op) {
		spec.Paths[path] = item
	}
}

// clone copies an annotated operation, so each route it documents changes
// its own copy.
func clone(op *openapi.Operation) *openapi.Operation {
	copied := *op
	copied.Tags = slices.Clone(op.Tags)
	copied.Parameters = slices.Clone(op.Parameters)
	copied.Responses = maps.Clone(op.Responses)
	copied.Security = slices.Clone(op.Security)
	if op.Security != nil && copied.Security == nil {
		copied.Security = []openapi.SecurityRequirement{}
	}
	if copied.Responses == nil {
		copied.Responses = map[string]*openapi.Response{}
	}

	return &copied
}

// production reports whether the application runs in production.
func production(cfg *config.Config) bool {
	return cfg.App.Env == config.Production
}
