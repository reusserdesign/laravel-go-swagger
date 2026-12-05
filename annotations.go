package swagger

import (
	"bufio"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

// annotations are what the comments of a documentation's Go files declare,
// in the style of swaggo/swag:
//
//	// @title Orders API
//	// @version 1.0
//	// @securityDefinitions.apikey Token
//	// @in header
//	// @name Authorization
//
//	// Store places an order.
//	//
//	// @Summary Place an order
//	// @Tags orders
//	// @Param order body StoreOrder true "The order"
//	// @Success 201 {object} models.Order
//	// @Failure 422 {object} ValidationErrors
//	// @Security Token
//	func Store(r *web.Request) *web.Response {
//
// An operation on a handler documents the routes that handler serves; one
// elsewhere names its route with @Router /api/orders [post].
type annotations struct {
	info         openapi.Info
	servers      []openapi.Server
	tags         []openapi.Tag
	schemes      map[string]*openapi.SecurityScheme
	security     []openapi.SecurityRequirement
	externalDocs *openapi.ExternalDocs
	operations   []*annotatedOperation
}

// annotatedOperation is an operation from a comment, with the handler it
// documents, the routes it names, or both.
type annotatedOperation struct {
	handler string
	routes  [][2]string // method, path
	op      *openapi.Operation
	at      string
	used    bool
}

// scanner reads annotations from Go files.
type scanner struct {
	schemas   *openapi.Schemas
	constants *regexp.Regexp
	values    map[string]string
	types     map[string]*typeDecl
	names     map[*typeDecl]string
	files     []*sourceFile
	modules   map[string]module
}

// sourceFile is one parsed file and what its types are resolved against.
type sourceFile struct {
	file       *ast.File
	path       string
	importPath string
	imports    map[string]string // name used in the file -> import path
	fset       *token.FileSet
}

// typeDecl is a type declared in one of the files.
type typeDecl struct {
	name string
	spec *ast.TypeSpec
	file *sourceFile
}

type module struct {
	dir, path string
}

func newScanner(schemas *openapi.Schemas, constants map[string]string) *scanner {
	s := &scanner{
		schemas: schemas,
		values:  constants,
		types:   map[string]*typeDecl{},
		names:   map[*typeDecl]string{},
		modules: map[string]module{},
	}
	var names []string
	for name := range constants {
		if name != "" {
			names = append(names, regexp.QuoteMeta(name))
		}
	}
	if len(names) > 0 {
		slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
		s.constants = regexp.MustCompile(`\b(` + strings.Join(names, "|") + `)\b`)
	}

	return s
}

// scan reads the annotations of the Go files under dirs that match pattern,
// except in exclude, test files, and vendor, testdata, and hidden
// directories. Directories that don't exist are skipped.
func (s *scanner) scan(dirs []string, exclude []string, pattern string) (*annotations, error) {
	fset := token.NewFileSet()
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("swagger: the annotations path %s isn't a directory", dir)
		}
		err = filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				name := entry.Name()
				if file != dir && (name == "vendor" || name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
					return filepath.SkipDir
				}
				if excluded(dir, file, exclude) {
					return filepath.SkipDir
				}

				return nil
			}
			if strings.HasSuffix(file, "_test.go") || !strings.HasSuffix(file, ".go") {
				return nil
			}
			if matched, _ := filepath.Match(pattern, entry.Name()); !matched {
				return nil
			}

			return s.parse(fset, file)
		})
		if err != nil {
			return nil, err
		}
	}

	return s.read()
}

// excluded reports whether dir, under root, is excluded: by its absolute
// path, its path relative to root, or its name.
func excluded(root, dir string, exclude []string) bool {
	rel, _ := filepath.Rel(root, dir)
	for _, skip := range exclude {
		switch {
		case skip == "":
		case filepath.IsAbs(skip) && filepath.Clean(skip) == dir:
			return true
		case !filepath.IsAbs(skip) && (filepath.Clean(skip) == rel || skip == filepath.Base(dir)):
			return true
		}
	}

	return false
}

func (s *scanner) parse(fset *token.FileSet, file string) error {
	parsed, err := parser.ParseFile(fset, file, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("swagger: %w", err)
	}

	source := &sourceFile{file: parsed, path: file, importPath: s.importPath(filepath.Dir(file)), imports: map[string]string{}, fset: fset}
	if source.importPath == "" {
		source.importPath = parsed.Name.Name
	}
	for _, spec := range parsed.Imports {
		importPath, _ := strconv.Unquote(spec.Path.Value)
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		source.imports[name] = importPath
	}
	s.files = append(s.files, source)

	for _, decl := range parsed.Decls {
		general, ok := decl.(*ast.GenDecl)
		if !ok || general.Tok != token.TYPE {
			continue
		}
		for _, spec := range general.Specs {
			typeSpec := spec.(*ast.TypeSpec)
			if typeSpec.Doc == nil && len(general.Specs) == 1 {
				typeSpec.Doc = general.Doc
			}
			s.types[source.importPath+"."+typeSpec.Name.Name] = &typeDecl{name: typeSpec.Name.Name, spec: typeSpec, file: source}
		}
	}

	return nil
}

// importPath returns the import path of the package in dir, from the
// go.mod above it.
func (s *scanner) importPath(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for search := abs; ; search = filepath.Dir(search) {
		mod, ok := s.modules[search]
		if !ok {
			mod = module{dir: search, path: modulePath(filepath.Join(search, "go.mod"))}
			s.modules[search] = mod
		}
		if mod.path != "" {
			rel, err := filepath.Rel(mod.dir, abs)
			if err != nil || rel == "." {
				return mod.path
			}

			return mod.path + "/" + filepath.ToSlash(rel)
		}
		if filepath.Dir(search) == search {
			return ""
		}
	}
}

func modulePath(gomod string) string {
	file, err := os.Open(gomod)
	if err != nil {
		return ""
	}
	defer file.Close()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}

	return ""
}

// read turns the comments of the parsed files into annotations.
func (s *scanner) read() (*annotations, error) {
	found := &annotations{schemes: map[string]*openapi.SecurityScheme{}}
	var problems []error
	for _, file := range s.files {
		handlers := map[*ast.CommentGroup]string{}
		for _, decl := range file.file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Doc != nil {
				handlers[fn.Doc] = handlerOf(file.importPath, fn)
			}
		}
		for _, group := range file.file.Comments {
			lines := s.lines(group)
			if len(lines) == 0 {
				continue
			}
			at := file.fset.Position(group.Pos()).String()
			if isGeneral(lines) {
				s.general(found, lines)

				continue
			}
			if !isOperation(lines) {
				continue
			}
			op, err := s.operation(lines, file)
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", at, err))

				continue
			}
			op.handler, op.at = handlers[group], at
			if op.handler == "" && len(op.routes) == 0 {
				problems = append(problems, fmt.Errorf("%s: an operation that isn't on a handler needs @Router", at))

				continue
			}
			found.operations = append(found.operations, op)
		}
	}

	return found, errors.Join(problems...)
}

// handlerOf names a function as the router names a handler.
func handlerOf(importPath string, fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return importPath + "." + fn.Name.Name
	}
	receiver := fn.Recv.List[0].Type
	if index, ok := receiver.(*ast.IndexExpr); ok {
		receiver = index.X
	}
	switch receiver := receiver.(type) {
	case *ast.StarExpr:
		if ident, ok := baseIdent(receiver.X); ok {
			return importPath + ".(*" + ident + ")." + fn.Name.Name
		}
	case *ast.Ident:
		return importPath + "." + receiver.Name + "." + fn.Name.Name
	}

	return ""
}

func baseIdent(expr ast.Expr) (string, bool) {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name, true
	case *ast.IndexExpr:
		return baseIdent(expr.X)
	case *ast.IndexListExpr:
		return baseIdent(expr.X)
	}

	return "", false
}

// annotation is one @key value line.
type annotation struct {
	// key is lowercased; name is as written.
	key, name, value string
}

// lines returns a comment's annotations, with constants replaced.
func (s *scanner) lines(group *ast.CommentGroup) []annotation {
	var lines []annotation
	for line := range strings.SplitSeq(group.Text(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "@") || len(line) < 2 {
			continue
		}
		key, value, _ := strings.Cut(line[1:], " ")
		if tab := strings.IndexByte(key, '\t'); tab >= 0 {
			key, value = key[:tab], key[tab+1:]+" "+value
		}
		value = strings.TrimSpace(value)
		if s.constants != nil {
			value = s.constants.ReplaceAllStringFunc(value, func(name string) string { return s.values[name] })
		}
		lines = append(lines, annotation{key: strings.ToLower(key), name: key, value: value})
	}

	return lines
}

var generalKeys = []string{"title", "version", "termsofservice", "host", "basepath", "schemes", "server"}

var generalPrefixes = []string{"contact.", "license.", "tag.", "securitydefinitions.", "externaldocs."}

func isGeneral(lines []annotation) bool {
	return slices.ContainsFunc(lines, func(line annotation) bool {
		if slices.Contains(generalKeys, line.key) {
			return true
		}

		return slices.ContainsFunc(generalPrefixes, func(prefix string) bool { return strings.HasPrefix(line.key, prefix) })
	})
}

var operationKeys = []string{"summary", "param", "success", "failure", "response", "router", "tags", "id", "produce", "accept", "deprecated", "security"}

func isOperation(lines []annotation) bool {
	return slices.ContainsFunc(lines, func(line annotation) bool { return slices.Contains(operationKeys, line.key) })
}

// general reads the API's info, servers, tags, and security schemes.
func (s *scanner) general(found *annotations, lines []annotation) {
	var (
		host, basePath string
		schemes        []string
		tag            *openapi.Tag
		scheme         *openapi.SecurityScheme
		flow           *openapi.OAuthFlow
	)
	for _, line := range lines {
		key, value := line.key, line.value
		switch {
		case key == "title":
			found.info.Title = value
		case key == "version":
			found.info.Version = value
		case key == "description":
			switch {
			case scheme != nil:
				scheme.Description = value
			case tag != nil:
				tag.Description = value
			case found.info.Description != "":
				found.info.Description += "\n" + value
			default:
				found.info.Description = value
			}
		case key == "termsofservice":
			found.info.TermsOfService = value
		case strings.HasPrefix(key, "contact."):
			if found.info.Contact == nil {
				found.info.Contact = &openapi.Contact{}
			}
			switch key {
			case "contact.name":
				found.info.Contact.Name = value
			case "contact.url":
				found.info.Contact.URL = value
			case "contact.email":
				found.info.Contact.Email = value
			}
		case strings.HasPrefix(key, "license."):
			if found.info.License == nil {
				found.info.License = &openapi.License{}
			}
			switch key {
			case "license.name":
				found.info.License.Name = value
			case "license.url":
				found.info.License.URL = value
			}
		case key == "host":
			host = value
		case key == "basepath":
			basePath = value
		case key == "schemes":
			schemes = strings.Fields(strings.ReplaceAll(value, ",", " "))
		case key == "server":
			url, description, _ := strings.Cut(value, " ")
			found.servers = append(found.servers, openapi.Server{URL: url, Description: strings.TrimSpace(description)})
		case key == "tag.name":
			found.tags = append(found.tags, openapi.Tag{Name: value})
			tag, scheme = &found.tags[len(found.tags)-1], nil
		case key == "tag.description" && tag != nil:
			tag.Description = value
		case key == "tag.docs.url" && tag != nil:
			if tag.ExternalDocs == nil {
				tag.ExternalDocs = &openapi.ExternalDocs{}
			}
			tag.ExternalDocs.URL = value
		case key == "tag.docs.description" && tag != nil:
			if tag.ExternalDocs == nil {
				tag.ExternalDocs = &openapi.ExternalDocs{}
			}
			tag.ExternalDocs.Description = value
		case key == "externaldocs.url" || key == "externaldocs.description":
			if found.externalDocs == nil {
				found.externalDocs = &openapi.ExternalDocs{}
			}
			if key == "externaldocs.url" {
				found.externalDocs.URL = value
			} else {
				found.externalDocs.Description = value
			}
		case strings.HasPrefix(key, "securitydefinitions."):
			scheme, flow, tag = securityScheme(strings.TrimPrefix(key, "securitydefinitions.")), nil, nil
			if scheme == nil {
				continue
			}
			found.schemes[value] = scheme
			if scheme.Flows != nil {
				flow = firstFlow(scheme.Flows)
			}
		case key == "in" && scheme != nil:
			scheme.In = value
		case key == "name" && scheme != nil:
			scheme.Name = value
		case key == "bearerformat" && scheme != nil:
			scheme.BearerFormat = value
		case key == "tokenurl" && flow != nil:
			flow.TokenURL = value
		case key == "authorizationurl" && flow != nil:
			flow.AuthorizationURL = value
		case key == "refreshurl" && flow != nil:
			flow.RefreshURL = value
		case strings.HasPrefix(key, "scope.") && flow != nil:
			flow.Scopes[line.name[len("scope."):]] = value
		case key == "security":
			found.security = append(found.security, parseSecurity(value))
		}
	}

	if host != "" || basePath != "" {
		if len(schemes) == 0 {
			prefix := ""
			if host != "" {
				prefix = "//" + host
			}
			found.servers = append(found.servers, openapi.Server{URL: prefix + basePath})
		}
		for _, scheme := range schemes {
			found.servers = append(found.servers, openapi.Server{URL: scheme + "://" + host + basePath})
		}
	}
}

// securityScheme returns the scheme a securityDefinitions annotation
// declares, such as apikey or oauth2.password.
func securityScheme(kind string) *openapi.SecurityScheme {
	oauth := func(flows openapi.OAuthFlows) *openapi.SecurityScheme {
		return &openapi.SecurityScheme{Type: "oauth2", Flows: &flows}
	}
	flow := func() *openapi.OAuthFlow { return &openapi.OAuthFlow{Scopes: map[string]string{}} }

	switch kind {
	case "apikey":
		return &openapi.SecurityScheme{Type: "apiKey", In: "header"}
	case "basic":
		return &openapi.SecurityScheme{Type: "http", Scheme: "basic"}
	case "bearer":
		return &openapi.SecurityScheme{Type: "http", Scheme: "bearer"}
	case "oauth2.application", "oauth2.clientcredentials":
		return oauth(openapi.OAuthFlows{ClientCredentials: flow()})
	case "oauth2.implicit":
		return oauth(openapi.OAuthFlows{Implicit: flow()})
	case "oauth2.password":
		return oauth(openapi.OAuthFlows{Password: flow()})
	case "oauth2.accesscode", "oauth2.authorizationcode":
		return oauth(openapi.OAuthFlows{AuthorizationCode: flow()})
	}

	return nil
}

func firstFlow(flows *openapi.OAuthFlows) *openapi.OAuthFlow {
	for _, flow := range []*openapi.OAuthFlow{flows.Implicit, flows.Password, flows.ClientCredentials, flows.AuthorizationCode} {
		if flow != nil {
			return flow
		}
	}

	return nil
}

// parseSecurity reads "Token", "OAuth2[read, write]", or "Token && Key".
func parseSecurity(value string) openapi.SecurityRequirement {
	requirement := openapi.SecurityRequirement{}
	for part := range strings.SplitSeq(value, "&&") {
		part = strings.TrimSpace(part)
		name, scopes, hasScopes := strings.Cut(part, "[")
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		requirement[name] = []string{}
		if hasScopes {
			for scope := range strings.SplitSeq(strings.TrimSuffix(strings.TrimSpace(scopes), "]"), ",") {
				if scope = strings.TrimSpace(scope); scope != "" {
					requirement[name] = append(requirement[name], scope)
				}
			}
		}
	}

	return requirement
}

var mimeAliases = map[string]string{
	"json":                  "application/json",
	"xml":                   "application/xml",
	"plain":                 "text/plain",
	"html":                  "text/html",
	"mpfd":                  "multipart/form-data",
	"x-www-form-urlencoded": "application/x-www-form-urlencoded",
	"json-api":              "application/vnd.api+json",
	"json-stream":           "application/x-json-stream",
	"octet-stream":          "application/octet-stream",
	"png":                   "image/png",
	"jpeg":                  "image/jpeg",
	"gif":                   "image/gif",
	"event-stream":          "text/event-stream",
}

func mimeTypes(value string) []string {
	var types []string
	for given := range strings.SplitSeq(strings.ReplaceAll(value, " ", ","), ",") {
		if given = strings.TrimSpace(given); given == "" {
			continue
		}
		if alias, ok := mimeAliases[strings.ToLower(given)]; ok {
			given = alias
		}
		types = append(types, given)
	}

	return types
}

// operation reads an operation's annotations.
func (s *scanner) operation(lines []annotation, file *sourceFile) (*annotatedOperation, error) {
	found := &annotatedOperation{op: &openapi.Operation{Responses: map[string]*openapi.Response{}}}
	accept, produce := []string{"application/json"}, []string{"application/json"}
	for _, line := range lines {
		switch line.key {
		case "accept":
			accept = mimeTypes(line.value)
		case "produce":
			produce = mimeTypes(line.value)
		}
	}

	op := found.op
	var problems []error
	var headers []annotation
	for _, line := range lines {
		key, value := line.key, line.value
		switch key {
		case "summary":
			op.Summary = value
		case "description":
			if op.Description != "" {
				op.Description += "\n"
			}
			op.Description += value
		case "id":
			op.OperationID = value
		case "tags":
			for tag := range strings.SplitSeq(value, ",") {
				if tag = strings.TrimSpace(tag); tag != "" {
					op.Tags = append(op.Tags, tag)
				}
			}
		case "deprecated":
			op.Deprecated = true
		case "security":
			op.Security = append(op.Security, parseSecurity(value))
		case "router":
			fields := strings.Fields(value)
			if len(fields) < 2 {
				problems = append(problems, fmt.Errorf("@Router %s needs a path and a [method]", value))

				continue
			}
			method := strings.ToUpper(strings.Trim(fields[1], "[]"))
			found.routes = append(found.routes, [2]string{method, normalizePath(fields[0])})
		case "param":
			if err := s.parameter(op, value, accept, file); err != nil {
				problems = append(problems, err)
			}
		case "success", "failure", "response":
			if err := s.response(op, value, produce, file); err != nil {
				problems = append(problems, err)
			}
		case "header":
			headers = append(headers, line)
		}
	}
	for _, line := range headers {
		if err := s.header(op, line.value, file); err != nil {
			problems = append(problems, err)
		}
	}

	return found, errors.Join(problems...)
}

// fields splits an annotation's value on spaces, keeping quoted text whole.
func fields(value string) []string {
	var out []string
	var current strings.Builder
	quoted, started := false, false
	for _, r := range value {
		switch {
		case r == '"':
			quoted, started = !quoted, true
		case (r == ' ' || r == '\t') && !quoted:
			if started {
				out = append(out, current.String())
				current.Reset()
				started = false
			}
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if started {
		out = append(out, current.String())
	}

	return out
}

var attribute = regexp.MustCompile(`(?i)(enums|default|example|minimum|maximum|minlength|maxlength|format|collectionformat)\(([^)]*)\)`)

// parameter reads @Param name in type required "description" attributes.
func (s *scanner) parameter(op *openapi.Operation, value string, accept []string, file *sourceFile) error {
	parts := fields(value)
	if len(parts) < 4 {
		return fmt.Errorf("@Param %s needs a name, a place, a type, and whether it's required", value)
	}
	name, in, kind := parts[0], strings.ToLower(parts[1]), parts[2]
	required, err := strconv.ParseBool(parts[3])
	if err != nil {
		return fmt.Errorf("@Param %s: %q isn't true or false", value, parts[3])
	}
	description := ""
	if len(parts) > 4 && !attribute.MatchString(parts[4]) {
		description = parts[4]
	}

	schema := s.typeSchema(kind, file)
	attributes(schema, value)

	switch in {
	case "path", "query", "header", "cookie":
		op.Parameters = setParameter(op.Parameters, openapi.Parameter{
			Name:        name,
			In:          in,
			Description: description,
			Required:    required || in == "path",
			Schema:      schema,
		})
	case "body":
		op.RequestBody = &openapi.RequestBody{Description: description, Required: required, Content: map[string]openapi.MediaType{}}
		for _, mime := range accept {
			op.RequestBody.Content[mime] = openapi.MediaType{Schema: schema}
		}
	case "formdata":
		mime := "multipart/form-data"
		if slices.Contains(accept, "application/x-www-form-urlencoded") && kind != "file" {
			mime = "application/x-www-form-urlencoded"
		}
		if op.RequestBody == nil {
			op.RequestBody = &openapi.RequestBody{Content: map[string]openapi.MediaType{}}
		}
		media, ok := op.RequestBody.Content[mime]
		if !ok || media.Schema == nil {
			media = openapi.MediaType{Schema: &openapi.Schema{Type: "object", Properties: openapi.Properties{}}}
		}
		if description != "" {
			schema.Description = description
		}
		media.Schema.Properties.Set(name, schema)
		if required {
			media.Schema.Required = append(media.Schema.Required, name)
			op.RequestBody.Required = true
		}
		op.RequestBody.Content[mime] = media
	default:
		return fmt.Errorf("@Param %s: the place %q isn't path, query, header, cookie, body, or formData", value, parts[1])
	}

	return nil
}

// attributes applies a @Param's Enums(), default(), and other attributes.
func attributes(schema *openapi.Schema, value string) {
	kind := schema.Type
	if kind == "array" && schema.Items != nil {
		kind = schema.Items.Type
	}
	for _, match := range attribute.FindAllStringSubmatch(value, -1) {
		name, given := strings.ToLower(match[1]), strings.TrimSpace(match[2])
		switch name {
		case "enums":
			var enum []any
			for item := range strings.SplitSeq(given, ",") {
				enum = append(enum, openapi.Typed(kind, strings.TrimSpace(item)))
			}
			if schema.Type == "array" && schema.Items != nil {
				schema.Items.Enum = enum
			} else {
				schema.Enum = enum
			}
		case "default":
			schema.Default = openapi.Typed(kind, given)
		case "example":
			schema.Example = openapi.Typed(kind, given)
		case "format":
			schema.Format = given
		case "minimum", "maximum", "minlength", "maxlength":
			number, err := strconv.ParseFloat(given, 64)
			if err != nil {
				continue
			}
			side := name[:3]
			bounded := schema.Type
			if strings.HasSuffix(name, "length") {
				bounded = "string"
			}
			openapi.SetBound(schema, bounded, side, number)
		}
	}
}

// response reads @Success code {kind} Type "description".
func (s *scanner) response(op *openapi.Operation, value string, produce []string, file *sourceFile) error {
	parts := fields(value)
	if len(parts) == 0 {
		return errors.New("a response needs a status")
	}
	codes := strings.Split(parts[0], ",")
	parts = parts[1:]

	var schema *openapi.Schema
	if len(parts) > 0 && strings.HasPrefix(parts[0], "{") {
		kind := strings.ToLower(strings.Trim(parts[0], "{}"))
		parts = parts[1:]
		target := ""
		if len(parts) > 0 && (kind == "object" || kind == "array") {
			target, parts = parts[0], parts[1:]
		} else if len(parts) > 1 {
			// {string} string "description"
			if _, primitive := primitives[strings.ToLower(parts[0])]; primitive {
				parts = parts[1:]
			}
		}
		switch kind {
		case "object":
			schema = s.typeSchema(target, file)
		case "array":
			schema = &openapi.Schema{Type: "array", Items: s.typeSchema(target, file)}
		default:
			schema = s.typeSchema(kind, file)
		}
	}
	description := strings.Join(parts, " ")

	for _, code := range codes {
		code = strings.TrimSpace(code)
		if code != "default" {
			status, err := strconv.Atoi(code)
			if err != nil {
				return fmt.Errorf("the response status %q isn't a number or default", code)
			}
			if description == "" {
				description = http.StatusText(status)
			}
		}
		response := &openapi.Response{Description: description}
		if response.Description == "" {
			response.Description = "Response"
		}
		if schema != nil {
			response.Content = map[string]openapi.MediaType{}
			for _, mime := range produce {
				response.Content[mime] = openapi.MediaType{Schema: schema}
			}
		}
		op.Responses[code] = response
	}

	return nil
}

// header reads @Header code {type} name "description".
func (s *scanner) header(op *openapi.Operation, value string, file *sourceFile) error {
	parts := fields(value)
	if len(parts) < 3 {
		return fmt.Errorf("@Header %s needs a status, a {type}, and a name", value)
	}
	header := openapi.Header{Schema: s.typeSchema(strings.Trim(parts[1], "{}"), file)}
	if len(parts) > 3 {
		header.Description = strings.Join(parts[3:], " ")
	}
	for code := range strings.SplitSeq(parts[0], ",") {
		for status, response := range op.Responses {
			if code == "all" || code == status {
				if response.Headers == nil {
					response.Headers = map[string]openapi.Header{}
				}
				response.Headers[parts[2]] = header
			}
		}
	}

	return nil
}

var primitives = map[string]openapi.Schema{
	"string":    {Type: "string"},
	"integer":   {Type: "integer"},
	"int":       {Type: "integer"},
	"int8":      {Type: "integer"},
	"int16":     {Type: "integer"},
	"int32":     {Type: "integer", Format: "int32"},
	"int64":     {Type: "integer", Format: "int64"},
	"uint":      {Type: "integer"},
	"uint8":     {Type: "integer"},
	"uint16":    {Type: "integer"},
	"uint32":    {Type: "integer"},
	"uint64":    {Type: "integer", Format: "int64"},
	"rune":      {Type: "integer"},
	"byte":      {Type: "integer"},
	"number":    {Type: "number"},
	"float32":   {Type: "number", Format: "float"},
	"float64":   {Type: "number", Format: "double"},
	"bool":      {Type: "boolean"},
	"boolean":   {Type: "boolean"},
	"object":    {Type: "object"},
	"file":      {Type: "string", Format: "binary"},
	"any":       {},
	"error":     {Type: "string"},
	"time.time": {Type: "string", Format: "date-time"},
}

// typeSchema returns the schema of a type an annotation names, such as
// string, []models.User, map[string]int, or User in the file's package.
func (s *scanner) typeSchema(name string, file *sourceFile) *openapi.Schema {
	name = strings.TrimSpace(name)
	switch {
	case strings.HasPrefix(name, "[]"):
		return &openapi.Schema{Type: "array", Items: s.typeSchema(name[2:], file)}
	case strings.HasPrefix(name, "map["):
		if end := strings.IndexByte(name, ']'); end > 0 {
			return &openapi.Schema{Type: "object", AdditionalProperties: s.typeSchema(name[end+1:], file)}
		}
	case name == "interface{}":
		return &openapi.Schema{}
	}
	if primitive, ok := primitives[strings.ToLower(name)]; ok {
		return &primitive
	}
	if decl := s.lookup(name, file); decl != nil {
		return s.declSchema(decl)
	}
	if s.schemas.Has(name) {
		return openapi.Ref(name)
	}

	return &openapi.Schema{Type: "object"}
}

// lookup finds a declared type by the name a file uses for it.
func (s *scanner) lookup(name string, file *sourceFile) *typeDecl {
	if pkg, typeName, qualified := strings.Cut(name, "."); qualified && !strings.Contains(typeName, ".") {
		if importPath, ok := file.imports[pkg]; ok {
			if decl := s.types[importPath+"."+typeName]; decl != nil {
				return decl
			}
		}
		for _, decl := range s.sortedTypes() {
			if decl.name == typeName && (path.Base(decl.file.importPath) == pkg || decl.file.file.Name.Name == pkg) {
				return decl
			}
		}

		return nil
	}
	if i := strings.LastIndex(name, "."); i > 0 {
		// A full import path, such as example.com/app/models.User.
		return s.types[name]
	}
	if decl := s.types[file.importPath+"."+name]; decl != nil {
		return decl
	}
	for _, decl := range s.sortedTypes() {
		if decl.name == name {
			return decl
		}
	}

	return nil
}

func (s *scanner) sortedTypes() []*typeDecl {
	keys := make([]string, 0, len(s.types))
	for key := range s.types {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	decls := make([]*typeDecl, len(keys))
	for i, key := range keys {
		decls[i] = s.types[key]
	}

	return decls
}

// declSchema returns a declared type's schema: a reference to a component
// for a struct, the underlying type's schema for anything else.
func (s *scanner) declSchema(decl *typeDecl) *openapi.Schema {
	structType, isStruct := decl.spec.Type.(*ast.StructType)
	if !isStruct {
		return s.exprSchema(decl.spec.Type, decl.file)
	}
	if name, ok := s.names[decl]; ok {
		return openapi.Ref(name)
	}

	name := decl.name
	if s.schemas.Has(name) {
		name = decl.file.file.Name.Name + "." + decl.name
		for i := 2; s.schemas.Has(name); i++ {
			name = decl.file.file.Name.Name + "." + decl.name + strconv.Itoa(i)
		}
	}
	s.names[decl] = name
	placeholder := &openapi.Schema{Type: "object"}
	s.schemas.Add(name, placeholder)
	*placeholder = *s.structSchema(structType, decl.file)
	if placeholder.Description == "" && decl.spec.Doc != nil {
		placeholder.Description = docText(decl.spec.Doc)
	}

	return openapi.Ref(name)
}

// docText is a comment's text without its annotations.
func docText(group *ast.CommentGroup) string {
	var kept []string
	for line := range strings.SplitSeq(strings.TrimSpace(group.Text()), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "@") {
			continue
		}
		kept = append(kept, line)
	}

	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func (s *scanner) exprSchema(expr ast.Expr, file *sourceFile) *openapi.Schema {
	switch expr := expr.(type) {
	case *ast.Ident:
		if primitive, ok := primitives[expr.Name]; ok && expr.Name != "object" && expr.Name != "file" {
			return &primitive
		}
		if decl := s.types[file.importPath+"."+expr.Name]; decl != nil {
			return s.declSchema(decl)
		}

		return &openapi.Schema{}
	case *ast.SelectorExpr:
		pkg, ok := expr.X.(*ast.Ident)
		if !ok {
			return &openapi.Schema{}
		}
		importPath := file.imports[pkg.Name]
		switch importPath + "." + expr.Sel.Name {
		case "time.Time":
			return &openapi.Schema{Type: "string", Format: "date-time"}
		case "time.Duration":
			return &openapi.Schema{Type: "integer", Format: "int64"}
		case "encoding/json.RawMessage", "encoding/json/jsontext.Value":
			return &openapi.Schema{}
		}
		if decl := s.types[importPath+"."+expr.Sel.Name]; decl != nil {
			return s.declSchema(decl)
		}
		if expr.Sel.Name == "UUID" || expr.Sel.Name == "ULID" {
			return &openapi.Schema{Type: "string", Format: strings.ToLower(expr.Sel.Name)}
		}

		return &openapi.Schema{}
	case *ast.StarExpr:
		return s.exprSchema(expr.X, file)
	case *ast.ArrayType:
		if ident, ok := expr.Elt.(*ast.Ident); ok && (ident.Name == "byte" || ident.Name == "uint8") {
			return &openapi.Schema{Type: "string", Format: "byte"}
		}

		return &openapi.Schema{Type: "array", Items: s.exprSchema(expr.Elt, file)}
	case *ast.MapType:
		return &openapi.Schema{Type: "object", AdditionalProperties: s.exprSchema(expr.Value, file)}
	case *ast.StructType:
		return s.structSchema(expr, file)
	case *ast.IndexExpr:
		return s.exprSchema(expr.X, file)
	case *ast.IndexListExpr:
		return s.exprSchema(expr.X, file)
	}

	return &openapi.Schema{}
}

// structSchema returns a struct type's schema, as encoding/json would
// marshal it.
func (s *scanner) structSchema(structType *ast.StructType, file *sourceFile) *openapi.Schema {
	schema := &openapi.Schema{Type: "object", Properties: openapi.Properties{}}
	s.addFields(schema, structType, file, map[*ast.StructType]bool{})

	return schema
}

func (s *scanner) addFields(schema *openapi.Schema, structType *ast.StructType, file *sourceFile, seen map[*ast.StructType]bool) {
	if seen[structType] {
		return
	}
	seen[structType] = true

	for _, field := range structType.Fields.List {
		tag := reflect.StructTag("")
		if field.Tag != nil {
			if unquoted, err := strconv.Unquote(field.Tag.Value); err == nil {
				tag = reflect.StructTag(unquoted)
			}
		}
		if tag.Get("json") == "-" {
			continue
		}
		jsonName, options, _ := strings.Cut(tag.Get("json"), ",")
		_, pointer := field.Type.(*ast.StarExpr)

		if len(field.Names) == 0 {
			if jsonName == "" {
				if embedded, embeddedFile := s.embeddedStruct(field.Type, file); embedded != nil {
					s.addFields(schema, embedded, embeddedFile, seen)

					continue
				}
			}
			name, _ := baseIdent(unstar(field.Type))
			if sel, ok := unstar(field.Type).(*ast.SelectorExpr); ok {
				name = sel.Sel.Name
			}
			s.addField(schema, cmpOr(jsonName, name), options, tag, field, file, pointer)

			continue
		}
		for _, ident := range field.Names {
			if !ident.IsExported() {
				continue
			}
			s.addField(schema, cmpOr(jsonName, ident.Name), options, tag, field, file, pointer)
		}
	}
}

func (s *scanner) addField(schema *openapi.Schema, name, options string, tag reflect.StructTag, field *ast.Field, file *sourceFile, pointer bool) {
	if name == "" {
		return
	}
	property := s.exprSchema(field.Type, file)
	if hasOption(options, "string") && (property.Type == "integer" || property.Type == "number" || property.Type == "boolean") {
		property = &openapi.Schema{Type: "string"}
	}
	property = openapi.ApplyTags(property, tag.Get, pointer)
	if property.Description == "" && property.Ref == "" {
		for _, doc := range []*ast.CommentGroup{field.Doc, field.Comment} {
			if doc != nil {
				described := *property
				described.Description = docText(doc)
				property = &described

				break
			}
		}
	}
	schema.Properties.Set(name, property)
	if !hasOption(options, "omitempty") && !hasOption(options, "omitzero") && !pointer && !slices.Contains(schema.Required, name) {
		schema.Required = append(schema.Required, name)
	}
}

func (s *scanner) embeddedStruct(expr ast.Expr, file *sourceFile) (*ast.StructType, *sourceFile) {
	var decl *typeDecl
	switch expr := unstar(expr).(type) {
	case *ast.Ident:
		decl = s.types[file.importPath+"."+expr.Name]
	case *ast.SelectorExpr:
		if pkg, ok := expr.X.(*ast.Ident); ok {
			decl = s.types[file.imports[pkg.Name]+"."+expr.Sel.Name]
		}
	}
	if decl == nil {
		return nil, nil
	}
	structType, ok := decl.spec.Type.(*ast.StructType)
	if !ok {
		return nil, nil
	}

	return structType, decl.file
}

func unstar(expr ast.Expr) ast.Expr {
	if star, ok := expr.(*ast.StarExpr); ok {
		return star.X
	}

	return expr
}

func hasOption(options, option string) bool {
	for given := range strings.SplitSeq(options, ",") {
		if given == option {
			return true
		}
	}

	return false
}

func cmpOr(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}
