# L5-Swagger for Laravel for Go

OpenAPI 3 documentation and Swagger UI for [Laravel for Go](https://go.laravel.com), after [L5-Swagger](https://github.com/DarkaOnLine/L5-Swagger): `l5-swagger:generate` writes `storage/api-docs/api-docs.json` (and a YAML copy), `/docs` serves it, and `/api/documentation` shows it in Swagger UI, with the same routes, route names, settings and environment variables.

L5-Swagger reads swagger-php annotations. Go has no attributes, so the document is built from what the application already knows:

- **The router.** Every route under `/api` (configurable) is documented, with its path parameters, and route names become operation IDs.
- **Go types attached to routes.** `Describe` gives a route a summary, a request body, query parameters and responses as Go types, whose schemas are derived by reflection.
- **Annotation comments.** swag-style comments (`@Summary`, `@Param`, `@Success`, `@Security`, `@title`, `@securityDefinitions.apikey`, ...) on handlers are read from the Go source, with schemas for the types they name. An annotated handler documents the routes it serves; `@Router` isn't needed.

## Install

```shell
go get github.com/reusserdesign/laravel-go-swagger
```

In `bootstrap/app.go`:

```go
import swagger "github.com/reusserdesign/laravel-go-swagger"

Packages: []laravel.Package{
	swagger.New(),
},
```

Then generate the document, or set `L5_SWAGGER_GENERATE_ALWAYS=true` in development to build it on each request:

```shell
laravel l5-swagger:generate
```

## Describing routes

Attach Go types to a route by its name, its method and path, or its handler:

```go
swagger.New(func(cfg *swagger.Config) {
	api := cfg.Documentation(cfg.Default)

	api.Describe("users.store", swagger.Operation{
		Summary: "Create a user",
		Tags:    []string{"users"},
		Body:    users.StoreUser{},
		Responses: map[int]swagger.Response{
			201: {Body: models.User{}},
			422: {Description: "The input is invalid"},
		},
	})
	api.Describe("GET /api/users", swagger.Operation{
		Query:     users.ListUsers{},
		Responses: map[int]swagger.Response{200: {Body: []models.User{}}},
	})
	api.Describe(health.Show, swagger.Operation{Security: swagger.NoSecurity})
})
```

Named struct types become component schemas. Fields follow `encoding/json`: `json` tags name them, `omitempty`/`omitzero` and pointers make them optional, pointers are nullable, and embedded structs are inlined. These tags add keywords: `description`, `title`, `format`, `pattern`, `example`, `default`, `enum:"a,b"`, `min`, `max` (a number's value, a string's length, an array's items), and `deprecated`, `readonly`, `writeonly` set to `"true"`. A type with an `OpenAPISchema() *openapi.Schema` method describes itself. `Customize` changes the built `openapi.Operation` for anything else.

## Annotations

The Go files under `app` (`Paths.Annotations`) are read, except tests, `vendor` and `testdata`. The constants in `Constants`, such as `L5_SWAGGER_CONST_HOST`, are replaced by their values:

```go
// Package app is the shop.
//
// @title Shop API
// @version 1.0
// @server L5_SWAGGER_CONST_HOST
// @securityDefinitions.apikey Token
// @in header
// @name Authorization
package app

// Store places an order.
//
// @Summary Place an order
// @Tags orders
// @Param order body StoreOrder true "The order"
// @Success 201 {object} models.Order
// @Failure 422 {object} map[string][]string
// @Security Token
func Store(r *web.Request) *web.Response {
```

Supported: `@title`, `@version`, `@description`, `@termsOfService`, `@contact.*`, `@license.*`, `@host`, `@BasePath`, `@schemes`, `@server`, `@tag.*`, `@externalDocs.*`, `@securityDefinitions.{apikey,basic,bearer,oauth2.*}` with `@in`, `@name`, `@bearerFormat`, `@tokenUrl`, `@authorizationUrl`, `@refreshUrl`, `@scope.*`, and on operations `@Summary`, `@Description`, `@ID`, `@Tags`, `@Accept`, `@Produce`, `@Param` (path, query, header, cookie, body, formData, with `Enums()`, `default()`, `example()`, `format()`, `minimum()`, `maximum()`, `minlength()`, `maxlength()`), `@Success`/`@Failure`/`@Response` (`{object}`, `{array}`, primitives, `{file}`), `@Header`, `@Security` (`A && B`, `OAuth2[read, write]`), `@Deprecated` and `@Router /path [method]`. A description overrides what an annotation says about the same route.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `L5_SWAGGER_GENERATE_ALWAYS` | `false` | Build the document on each request for it |
| `L5_SWAGGER_GENERATE_YAML_COPY` | `false` | Also write `api-docs.yaml` |
| `L5_FORMAT_TO_USE_FOR_DOCS` | `json` | `json` or `yaml`: the document Swagger UI loads |
| `L5_SWAGGER_OPEN_API_SPEC_VERSION` | `3.0.0` | `3.0.0` or `3.1.0` (nullable becomes a `null` type) |
| `L5_SWAGGER_BASE_PATH` | none | Added to the document's servers |
| `L5_SWAGGER_USE_ABSOLUTE_PATH` | `true` | Absolute URLs in Swagger UI |
| `L5_SWAGGER_UI_ASSETS_PATH` | the embedded copy | A directory, relative to the base path, to serve Swagger UI's files from |
| `L5_SWAGGER_OPERATIONS_SORT` | none | `alpha` or `method` |
| `L5_SWAGGER_UI_DARK_MODE` | `false` | |
| `L5_SWAGGER_UI_DOC_EXPANSION` | `none` | `list`, `full` or `none` |
| `L5_SWAGGER_UI_FILTERS` | `true` | |
| `L5_SWAGGER_UI_PERSIST_AUTHORIZATION` | `false` | |
| `L5_SWAGGER_CONST_HOST` | `http://my-default-host.com` | A constant for annotations |

Everything else in `config/l5-swagger.php` is a field of `swagger.Config` and `swagger.Documentation`: routes, group options, per-route middleware, paths, scan options, security definitions, the additional config URL, the validator URL, PKCE, and constants. Security schemes and requirements are added after the build, replacing annotated schemes of the same names:

```go
swagger.New(func(cfg *swagger.Config) {
	api := cfg.Documentation(cfg.Default)
	api.SecurityDefinitions.SecuritySchemes["sanctum"] = &openapi.SecurityScheme{
		Type: "apiKey", Name: "Authorization", In: "header",
	}
	api.SecurityDefinitions.Security = []openapi.SecurityRequirement{{"sanctum": {}}}
	api.ScanOptions.Processors = append(api.ScanOptions.Processors, func(ctx context.Context, doc *openapi.Document) error {
		doc.Info.Description = "Generated"
		return nil
	})
})
```

### Multiple documentations

`cfg.Add` adds a documentation that starts from the defaults the environment set. Its routes and files end in its name, so they don't take the default documentation's:

```go
cfg.Add("admin", func(doc *swagger.Documentation) {
	doc.Title = "Admin API"
	doc.Paths.Annotations = []string{"app/admin"}
	doc.ScanOptions.Routes = []string{"/api/admin"}
})
// GET /api/documentation/admin, /docs/admin, storage/api-docs/api-docs-admin.json
```

Swagger UI lists every documentation.

### Keeping the documentation private

The routes are public unless you add middleware, as in L5-Swagger. In production, add authentication to each route, or to the group:

```go
api.Routes.Middleware.API = []web.Middleware{auth.Authenticate{}}
api.Routes.Middleware.Docs = []web.Middleware{auth.Authenticate{}}
api.Routes.Group = swagger.GroupOptions{Prefix: "internal", Middleware: []web.Middleware{basicAuth}}
```

The routes are bare, so they run no group's middleware but these: for session authentication, add the web group's middleware as well.

## Routes

| Route | Name | |
| --- | --- | --- |
| `GET /api/documentation` | `l5-swagger.default.api` | Swagger UI |
| `GET /docs` | `l5-swagger.default.docs` | The document, JSON or YAML |
| `GET /docs/asset/{asset}` | `l5-swagger.default.asset` | Swagger UI's files, cached for a year |
| `GET /api/oauth2-callback` | `l5-swagger.default.oauth2_callback` | Where OAuth 2 servers send Swagger UI's users back |

An empty route path leaves its route out. Swagger UI's page is the view `l5-swagger::index`, rendered with `swagger.Page`; copy it with `laravel vendor:publish l5-swagger index` to change it.

## Commands

| Command | |
| --- | --- |
| `l5-swagger:generate [documentation] [--all]` | Write the default documentation, the one named, or every one |

`swagger.From(ctx).Build(ctx, "default")` returns the document without writing it, such as for a test.

## Differences from L5-Swagger

- swagger-php annotations and attributes are PHP-only. The document comes from the router, `Describe`, and swag-style comments instead. The swagger-php scan options (`mode`, `plugins`, `analyser`, `analysis`, `generator_factory`, `builder_factory`, `default_processors_configuration`) have no counterpart; `ScanOptions.Processors` takes Go functions that change the built document.
- Undocumented routes under `ScanOptions.Routes` (`/api`) are included, with a `200` response, so the document is useful before anything is described. Set it to `nil` to document only what's described or annotated.
- Swagger UI ([swagger-ui-dist](https://www.npmjs.com/package/swagger-ui-dist) 5.36.0) is embedded, so `L5_SWAGGER_UI_ASSETS_PATH` is empty unless you serve your own copy. The OAuth 2 redirect page loads its script from the asset route, which L5-Swagger doesn't serve.
- `proxy` is left out: the framework decides which proxies to trust for every request.
- Each documentation added with `cfg.Add` gets routes and file names of its own, since the router refuses two routes on one path where Laravel lets the last one win.
- A setting that can't work, such as `L5_FORMAT_TO_USE_FOR_DOCS=xml`, stops the application from starting.

## Testing

```shell
go test -race ./...
```

## License

MIT. Swagger UI in `dist/` is Apache-2.0, Copyright SmartBear Software Inc.; see `dist/LICENSE` and `dist/NOTICE`. The Swagger UI page is adapted from L5-Swagger's view, MIT, Copyright (c) 2016 Darius Matulionis.
