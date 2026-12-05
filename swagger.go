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
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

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

// Register installs the package and its l5-swagger:generate command.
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
	app.Services(docs)
	app.Commands(&GenerateDocs{})
	app.Bare(func(route *routing.Router, _ *config.Config) {
		// Every router shares one table, so this one lists the application's
		// routes too once they're all registered.
		docs.routes = route.Routes
	})

	return nil
}

var _ laravel.Package = (*Swagger)(nil)
