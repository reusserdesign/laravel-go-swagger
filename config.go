package swagger

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

// Config is L5-Swagger's settings: the documentations, each with its own
// routes, sources and files. [New]'s configure functions receive it after
// the environment has been read:
//
//	swagger.New(func(cfg *swagger.Config) {
//		api := cfg.Documentation(cfg.Default)
//		api.Title = "Orders API"
//		api.Describe("orders.store", swagger.Operation{Summary: "Place an order", Body: orders.StoreOrder{}})
//
//		cfg.Add("admin", func(doc *swagger.Documentation) {
//			doc.Paths.Annotations = []string{"app/admin"}
//		})
//	})
type Config struct {
	// Default names the documentation l5-swagger:generate builds without an
	// argument: default.
	Default string
	// Documentations are the documentations, in the order Swagger UI lists
	// them.
	Documentations []*Documentation

	// defaults are what a documentation that Add makes starts from, as
	// l5-swagger.defaults is merged into each documentation.
	defaults Documentation
}

// Documentation is one OpenAPI document: where it comes from, where it's
// written, and the routes that serve it.
type Documentation struct {
	// Name identifies the documentation, as in l5-swagger:generate admin and
	// the route names l5-swagger.admin.api.
	Name string
	// Title is the page title and the name Swagger UI lists the document
	// under: L5 Swagger UI for the default documentation, and the name for
	// those Add makes.
	Title string

	Routes Routes
	Paths  Paths
	// ScanOptions are what builds the document.
	ScanOptions ScanOptions
	// SecurityDefinitions are added to the document after it's built,
	// replacing any of the same names.
	SecurityDefinitions SecurityDefinitions

	// GenerateAlways builds the document on each request for it, for
	// development. L5_SWAGGER_GENERATE_ALWAYS sets it.
	GenerateAlways bool
	// GenerateYAMLCopy writes a YAML copy beside the JSON.
	// L5_SWAGGER_GENERATE_YAML_COPY sets it.
	GenerateYAMLCopy bool
	// AdditionalConfigURL is an http or https URL Swagger UI loads more
	// configuration from. Other schemes are ignored.
	AdditionalConfigURL string
	// OperationsSort sorts Swagger UI's operations: alpha or method, or
	// as the document lists them when empty. L5_SWAGGER_OPERATIONS_SORT sets
	// it.
	OperationsSort string
	// ValidatorURL is the validator Swagger UI checks the document with; it
	// checks nothing when empty.
	ValidatorURL string
	UI           UI
	// Constants are replaced by their values in annotations, such as
	// L5_SWAGGER_CONST_HOST in "@server L5_SWAGGER_CONST_HOST".
	Constants map[string]string

	// Info is the document's info. Annotations fill what it leaves empty;
	// the title is APP_NAME and the version 1.0.0 when neither does.
	Info openapi.Info
	// Servers are added before the base path's.
	Servers []openapi.Server
	// Tags describe the tags operations use.
	Tags []openapi.Tag

	operations []described
}

// Routes are the documentation's routes. An empty path leaves its route
// out, as an unset key does in L5-Swagger.
type Routes struct {
	// API serves Swagger UI: api/documentation.
	API string
	// Docs serves the document: docs. Swagger UI's assets are served under
	// it, at docs/asset/{asset}.
	Docs string
	// OAuth2Callback is where an OAuth 2 server sends Swagger UI's users
	// back: api/oauth2-callback.
	OAuth2Callback string
	// Middleware are added to each route, such as authentication that keeps
	// the documentation private.
	Middleware RouteMiddleware
	// Group are the options of the group all the routes are in.
	Group GroupOptions
}

// RouteMiddleware are the middleware of each documentation route. They're
// empty unless set, so the documentation is public: add authentication in
// production.
type RouteMiddleware struct {
	API            []web.Middleware
	Asset          []web.Middleware
	Docs           []web.Middleware
	OAuth2Callback []web.Middleware
}

// GroupOptions are a route group's options, as group_options are.
type GroupOptions struct {
	Prefix     string
	Domain     string
	Middleware []web.Middleware
}

// Paths are where the documentation's files are.
type Paths struct {
	// UseAbsolutePath gives Swagger UI absolute URLs. L5_SWAGGER_USE_ABSOLUTE_PATH
	// sets it, and it's true unless set.
	UseAbsolutePath bool
	// SwaggerUIAssetsPath is a directory, relative to the base path, to serve
	// Swagger UI's assets from in place of the copy embedded in the package.
	// L5_SWAGGER_UI_ASSETS_PATH sets it.
	SwaggerUIAssetsPath string
	// DocsJSON and DocsYAML are the documents' file names: api-docs.json and
	// api-docs.yaml.
	DocsJSON string
	DocsYAML string
	// FormatToUseForDocs is json or yaml: the document Swagger UI loads.
	// L5_FORMAT_TO_USE_FOR_DOCS sets it.
	FormatToUseForDocs string
	// Annotations are the directories, relative to the base path, whose Go
	// files' annotation comments are read: app.
	Annotations []string
	// Docs is the directory the documents are written to: storage/api-docs.
	Docs string
	// Base is the API's base path or URL, added to the document's servers.
	// L5_SWAGGER_BASE_PATH sets it.
	Base string
	// Excludes are directories under Annotations that aren't read: absolute
	// paths, paths relative to an annotations directory, or names.
	Excludes []string
}

// ScanOptions are what builds the document.
type ScanOptions struct {
	// Pattern is the file names read for annotations: *.go. Test files are
	// never read.
	Pattern string
	// Exclude are directories that aren't read, as Paths.Excludes are, in
	// place of them when set.
	Exclude []string
	// OpenAPISpecVersion is 3.0.0 or 3.1.0. L5_SWAGGER_OPEN_API_SPEC_VERSION
	// sets it.
	OpenAPISpecVersion string
	// Routes are the path prefixes of routes documented even without an
	// annotation or [Documentation.Describe], from what the router knows:
	// /api. Empty documents only described routes.
	Routes []string
	// Processors change the built document in turn, before the security
	// definitions are added.
	Processors []Processor
}

// Processor changes a built document, as swagger-php's processors do.
type Processor func(ctx context.Context, doc *openapi.Document) error

// SecurityDefinitions are the security schemes and requirements added to
// the document.
type SecurityDefinitions struct {
	SecuritySchemes map[string]*openapi.SecurityScheme
	Security        []openapi.SecurityRequirement
}

// UI are Swagger UI's settings.
type UI struct {
	Display       Display
	Authorization Authorization
}

// Display is how Swagger UI looks.
type Display struct {
	// DarkMode is L5_SWAGGER_UI_DARK_MODE.
	DarkMode bool
	// DocExpansion is list, full, or none: L5_SWAGGER_UI_DOC_EXPANSION.
	DocExpansion string
	// Filter shows the tag filter: L5_SWAGGER_UI_FILTERS, true unless set.
	Filter bool
}

// Authorization is how Swagger UI authorizes requests.
type Authorization struct {
	// PersistAuthorization keeps authorizations across reloads:
	// L5_SWAGGER_UI_PERSIST_AUTHORIZATION.
	PersistAuthorization bool
	OAuth2               OAuth2
}

// OAuth2 is Swagger UI's OAuth 2 settings.
type OAuth2 struct {
	// UsePKCEWithAuthorizationCodeGrant adds PKCE to the authorization code
	// flow.
	UsePKCEWithAuthorizationCodeGrant bool
}

// Documentation returns the documentation called name, or nil.
func (c *Config) Documentation(name string) *Documentation {
	i := slices.IndexFunc(c.Documentations, func(doc *Documentation) bool { return doc.Name == name })
	if i < 0 {
		return nil
	}

	return c.Documentations[i]
}

// Add adds a documentation called name, starting from the defaults that the
// environment set, and returns it. So that its routes don't take the default
// documentation's, they end in its name: api/documentation/admin, docs/admin
// and api/oauth2-callback/admin; its files are api-docs-admin.json and
// api-docs-admin.yaml. Adding a name again replaces it.
func (c *Config) Add(name string, configure ...func(doc *Documentation)) *Documentation {
	doc := c.defaults.clone()
	doc.Name = name
	for _, path := range []*string{&doc.Routes.API, &doc.Routes.Docs, &doc.Routes.OAuth2Callback} {
		if *path != "" {
			*path = strings.TrimRight(*path, "/") + "/" + name
		}
	}
	doc.Paths.DocsJSON = "api-docs-" + name + ".json"
	doc.Paths.DocsYAML = "api-docs-" + name + ".yaml"
	for _, change := range configure {
		change(doc)
	}
	if i := slices.IndexFunc(c.Documentations, func(d *Documentation) bool { return d.Name == name }); i >= 0 {
		c.Documentations[i] = doc
	} else {
		c.Documentations = append(c.Documentations, doc)
	}

	return doc
}

func (d Documentation) clone() *Documentation {
	d.Routes.Middleware.API = slices.Clone(d.Routes.Middleware.API)
	d.Routes.Middleware.Asset = slices.Clone(d.Routes.Middleware.Asset)
	d.Routes.Middleware.Docs = slices.Clone(d.Routes.Middleware.Docs)
	d.Routes.Middleware.OAuth2Callback = slices.Clone(d.Routes.Middleware.OAuth2Callback)
	d.Routes.Group.Middleware = slices.Clone(d.Routes.Group.Middleware)
	d.Paths.Annotations = slices.Clone(d.Paths.Annotations)
	d.Paths.Excludes = slices.Clone(d.Paths.Excludes)
	d.ScanOptions.Exclude = slices.Clone(d.ScanOptions.Exclude)
	d.ScanOptions.Routes = slices.Clone(d.ScanOptions.Routes)
	d.ScanOptions.Processors = slices.Clone(d.ScanOptions.Processors)
	schemes := make(map[string]*openapi.SecurityScheme, len(d.SecurityDefinitions.SecuritySchemes))
	for name, scheme := range d.SecurityDefinitions.SecuritySchemes {
		schemes[name] = scheme
	}
	d.SecurityDefinitions.SecuritySchemes = schemes
	d.SecurityDefinitions.Security = slices.Clone(d.SecurityDefinitions.Security)
	constants := make(map[string]string, len(d.Constants))
	for name, value := range d.Constants {
		constants[name] = value
	}
	d.Constants = constants
	d.Servers = slices.Clone(d.Servers)
	d.Tags = slices.Clone(d.Tags)
	d.operations = slices.Clone(d.operations)

	return &d
}

// configFromEnv reads the settings, as config/l5-swagger.php does.
func configFromEnv(env *config.Env, app *config.Config) Config {
	defaults := Documentation{
		Routes: Routes{
			API:            "api/documentation",
			Docs:           "docs",
			OAuth2Callback: "api/oauth2-callback",
		},
		Paths: Paths{
			UseAbsolutePath:     env.Bool("L5_SWAGGER_USE_ABSOLUTE_PATH", true),
			SwaggerUIAssetsPath: env.String("L5_SWAGGER_UI_ASSETS_PATH", ""),
			DocsJSON:            "api-docs.json",
			DocsYAML:            "api-docs.yaml",
			FormatToUseForDocs:  env.String("L5_FORMAT_TO_USE_FOR_DOCS", "json"),
			Annotations:         []string{"app"},
			Docs:                app.App.StoragePath("api-docs"),
			Base:                env.String("L5_SWAGGER_BASE_PATH", ""),
		},
		ScanOptions: ScanOptions{
			Pattern:            "*.go",
			OpenAPISpecVersion: env.String("L5_SWAGGER_OPEN_API_SPEC_VERSION", openapi.Version30),
			Routes:             []string{"/api"},
		},
		SecurityDefinitions: SecurityDefinitions{SecuritySchemes: map[string]*openapi.SecurityScheme{}},
		GenerateAlways:      env.Bool("L5_SWAGGER_GENERATE_ALWAYS", false),
		GenerateYAMLCopy:    env.Bool("L5_SWAGGER_GENERATE_YAML_COPY", false),
		OperationsSort:      env.String("L5_SWAGGER_OPERATIONS_SORT", ""),
		UI: UI{
			Display: Display{
				DarkMode:     env.Bool("L5_SWAGGER_UI_DARK_MODE", false),
				DocExpansion: env.String("L5_SWAGGER_UI_DOC_EXPANSION", "none"),
				Filter:       env.Bool("L5_SWAGGER_UI_FILTERS", true),
			},
			Authorization: Authorization{
				PersistAuthorization: env.Bool("L5_SWAGGER_UI_PERSIST_AUTHORIZATION", false),
			},
		},
		Constants: map[string]string{
			"L5_SWAGGER_CONST_HOST": env.String("L5_SWAGGER_CONST_HOST", "http://my-default-host.com"),
		},
	}

	first := defaults.clone()
	first.Name, first.Title = "default", "L5 Swagger UI"

	return Config{
		Default:        "default",
		Documentations: []*Documentation{first},
		defaults:       defaults,
	}
}

// check reports settings that can't work, when the application starts.
func (c *Config) check() error {
	var problems []error
	if c.Documentation(c.Default) == nil {
		problems = append(problems, fmt.Errorf("swagger: the default documentation %q isn't configured", c.Default))
	}
	seen := map[string]bool{}
	for _, doc := range c.Documentations {
		switch {
		case doc.Name == "":
			problems = append(problems, errors.New("swagger: a documentation has no name"))
		case strings.ContainsAny(doc.Name, "/\\ "):
			problems = append(problems, fmt.Errorf("swagger: the documentation name %q can't hold slashes or spaces", doc.Name))
		case seen[doc.Name]:
			problems = append(problems, fmt.Errorf("swagger: there are two documentations called %q", doc.Name))
		}
		seen[doc.Name] = true
		if format := doc.Paths.FormatToUseForDocs; format != "json" && format != "yaml" {
			problems = append(problems, fmt.Errorf("swagger: %s: L5_FORMAT_TO_USE_FOR_DOCS is %q, not json or yaml", doc.Name, format))
		}
		if version := doc.ScanOptions.OpenAPISpecVersion; !strings.HasPrefix(version, "3.0.") && !strings.HasPrefix(version, "3.1.") {
			problems = append(problems, fmt.Errorf("swagger: %s: L5_SWAGGER_OPEN_API_SPEC_VERSION is %q, not 3.0.x or 3.1.x", doc.Name, version))
		}
		if expansion := doc.UI.Display.DocExpansion; expansion != "list" && expansion != "full" && expansion != "none" {
			problems = append(problems, fmt.Errorf("swagger: %s: L5_SWAGGER_UI_DOC_EXPANSION is %q, not list, full or none", doc.Name, expansion))
		}
		if sort := doc.OperationsSort; sort != "" && sort != "alpha" && sort != "method" {
			problems = append(problems, fmt.Errorf("swagger: %s: L5_SWAGGER_OPERATIONS_SORT is %q, not alpha or method", doc.Name, sort))
		}
		if doc.Paths.Docs == "" {
			problems = append(problems, fmt.Errorf("swagger: %s: the docs directory is empty", doc.Name))
		}
	}

	return errors.Join(problems...)
}

// docsFile returns the path of the document Swagger UI loads.
func (d *Documentation) docsFile() string {
	if d.Paths.FormatToUseForDocs == "yaml" {
		return filepath.Join(d.Paths.Docs, d.Paths.DocsYAML)
	}

	return filepath.Join(d.Paths.Docs, d.Paths.DocsJSON)
}
