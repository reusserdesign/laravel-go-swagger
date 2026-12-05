// Package swagger serves OpenAPI documentation and Swagger UI for Laravel
// for Go, after L5-Swagger (darkaonline/l5-swagger).
//
// The document is built from the routes the router knows, described by Go
// types attached to them with [Documentation.Describe], by swag-style
// annotation comments on their handlers, or both:
//
//	Packages: []laravel.Package{
//		swagger.New(func(cfg *swagger.Config) {
//			cfg.Documentation(cfg.Default).Describe(users.Store, swagger.Operation{
//				Summary:   "Create a user",
//				Body:      users.StoreUser{},
//				Responses: map[int]swagger.Response{201: {Body: models.User{}}},
//			})
//		}),
//	},
//
// laravel l5-swagger:generate writes storage/api-docs/api-docs.json, which
// /docs serves and Swagger UI at /api/documentation shows.
package swagger

import (
	"context"
	"embed"
	"io/fs"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

//go:embed views
var views embed.FS

// Swagger is the package. Install it with laravel.Options.Packages.
type Swagger struct {
	configure []func(cfg *Config)
}

// New returns the package. Each configure function changes the settings
// read from the environment.
func New(configure ...func(cfg *Config)) *Swagger {
	return &Swagger{configure: configure}
}

// Docs builds and serves an application's documentations.
type Docs struct {
	config   Config
	basePath string
	appName  string
	app      *config.Config
	// routes returns the routes the application's router knows.
	routes func() []web.Route
	mu     sync.Mutex
}

// From returns the Docs that ctx's application installed.
func From(ctx context.Context) *Docs {
	return laravel.ServicesOf[*Docs](ctx)
}

// Config returns the settings.
func (d *Docs) Config() *Config {
	return &d.config
}

// Register installs the package. For each documentation, in a group with
// its group options, it serves:
//
//	GET /api/documentation        l5-swagger.default.api              Swagger UI
//	GET /docs                     l5-swagger.default.docs             the document
//	GET /docs/asset/{asset}       l5-swagger.default.asset            Swagger UI's assets
//	GET /api/oauth2-callback      l5-swagger.default.oauth2_callback  OAuth 2 redirects
//
// The routes are bare: they run no group's middleware but their own.
func (s *Swagger) Register(app *laravel.Registrar) error {
	appConfig := app.Config()
	cfg := configFromEnv(app.Env(), appConfig)
	for _, change := range s.configure {
		change(&cfg)
	}
	if err := cfg.check(); err != nil {
		return err
	}

	docs := &Docs{config: cfg, basePath: appConfig.App.BasePath, appName: appConfig.App.Name, app: appConfig}
	files, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}

	app.Services(docs)
	app.Views("l5-swagger", files)
	app.Commands(&GenerateDocs{})
	app.Bare(func(route *routing.Router, _ *config.Config) {
		// Every router shares one table, so this one lists the application's
		// routes too once they're all registered.
		docs.routes = route.Routes
		for _, doc := range docs.config.Documentations {
			docs.register(route, doc)
		}
	})

	return nil
}

func (d *Docs) register(route *routing.Router, doc *Documentation) {
	group := route
	if doc.Routes.Group.Domain != "" {
		group = group.Domain(doc.Routes.Group.Domain)
	}
	if doc.Routes.Group.Prefix != "" {
		group = group.Prefix(doc.Routes.Group.Prefix)
	}
	if len(doc.Routes.Group.Middleware) > 0 {
		group = group.Middleware(doc.Routes.Group.Middleware...)
	}

	name := "l5-swagger." + doc.Name + "."
	if doc.Routes.API != "" {
		group.Get(doc.Routes.API, d.api(doc)).Middleware(doc.Routes.Middleware.API...).Name(name + "api")
	}
	if doc.Routes.Docs != "" {
		group.Get(doc.Routes.Docs, d.docs(doc)).Middleware(doc.Routes.Middleware.Docs...).Name(name + "docs")
		group.Get(doc.Routes.Docs+"/asset/{asset}", d.asset(doc)).Middleware(doc.Routes.Middleware.Asset...).Name(name + "asset")
	}
	if doc.Routes.OAuth2Callback != "" {
		group.Get(doc.Routes.OAuth2Callback, d.oauth2Callback(doc)).Middleware(doc.Routes.Middleware.OAuth2Callback...).Name(name + "oauth2_callback")
	}
}

var _ laravel.Package = (*Swagger)(nil)
