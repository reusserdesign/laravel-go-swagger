package swagger_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/urls"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	swagger "github.com/reusserdesign/laravel-go-swagger"
	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

func TestGenerateWritesTheDocument(t *testing.T) {
	client := newApp(t, nil)
	client.Command("l5-swagger:generate").AssertSuccessful().AssertErrorOutputContains("Regenerating docs default")

	dir := config.From(client.Context()).App.StoragePath("api-docs")
	doc := document(t, readFile(t, filepath.Join(dir, "api-docs.json")))
	if at(t, doc, "info", "title") != "Shop API" {
		t.Errorf("got %v", at(t, doc, "info"))
	}
	if _, err := os.Stat(filepath.Join(dir, "api-docs.yaml")); err == nil {
		t.Error("a YAML copy was written without L5_SWAGGER_GENERATE_YAML_COPY")
	}

	body := string(readFile(t, filepath.Join(dir, "api-docs.json")))
	if !strings.Contains(body, `"/api/orders": {`) || !strings.Contains(body, "\n    \"info\": {") {
		t.Errorf("the JSON isn't pretty with unescaped slashes:\n%.300s", body)
	}
}

func TestGenerateAYAMLCopy(t *testing.T) {
	client := newApp(t, nil, laraveltest.Env(map[string]string{"L5_SWAGGER_GENERATE_YAML_COPY": "true"}))
	client.Command("l5-swagger:generate default").AssertSuccessful()
	yaml := string(readFile(t, config.From(client.Context()).App.StoragePath("api-docs", "api-docs.yaml")))
	if !strings.HasPrefix(yaml, "openapi: \"3.0.0\"\ninfo:\n  title: \"Shop API\"\n") || !strings.Contains(yaml, "\n  /api/orders:\n") {
		t.Errorf("got:\n%.400s", yaml)
	}
}

func TestGenerateNamedAndAllDocumentations(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		cfg.Add("admin", func(doc *swagger.Documentation) {
			doc.Title = "Admin API"
			doc.Paths.Annotations = nil
			doc.ScanOptions.Routes = []string{"/api/users"}
		})
	})
	dir := config.From(client.Context()).App.StoragePath("api-docs")

	client.Command("l5-swagger:generate admin").AssertSuccessful().AssertErrorOutputContains("Regenerating docs admin")
	admin := document(t, readFile(t, filepath.Join(dir, "api-docs-admin.json")))
	paths := at(t, admin, "paths").(map[string]any)
	if _, ok := paths["/api/orders"]; ok || len(paths) != 2 {
		t.Errorf("the admin documentation's paths: got %v", paths)
	}
	if _, err := os.Stat(filepath.Join(dir, "api-docs.json")); err == nil {
		t.Error("the default documentation was generated too")
	}

	client.Command("l5-swagger:generate --all").AssertSuccessful().
		AssertErrorOutputContains("Regenerating docs default").AssertErrorOutputContains("Regenerating docs admin")
	readFile(t, filepath.Join(dir, "api-docs.json"))

	client.Command("l5-swagger:generate missing").AssertFailed()
}

func TestTheDocsRoute(t *testing.T) {
	client := newApp(t, nil)
	assertCause(t, client.Get("/docs").AssertNotFound(), "Unable to locate documentation file at")

	client.Command("l5-swagger:generate").AssertSuccessful()
	res := client.Get("/docs?api-docs.json").AssertOK().AssertHeader("Content-Type", "application/json")
	if doc := document(t, []byte(res.Body)); at(t, doc, "info", "title") != "Shop API" {
		t.Errorf("got %v", doc)
	}
}

func TestTheDocsRouteGeneratesAlways(t *testing.T) {
	client := newApp(t, nil, laraveltest.Env(map[string]string{"L5_SWAGGER_GENERATE_ALWAYS": "true"}))
	res := client.Get("/docs").AssertOK()
	if doc := document(t, []byte(res.Body)); at(t, doc, "info", "title") != "Shop API" {
		t.Errorf("got %v", doc)
	}
}

func TestTheDocsRouteReportsAFailedGeneration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.GenerateAlways = true
		doc.Paths.Docs = file
	})
	assertCause(t, client.Get("/docs").AssertNotFound(), "Unable to generate documentation file to")
}

func TestTheDocsRouteServesYAML(t *testing.T) {
	client := newApp(t, nil, laraveltest.Env(map[string]string{
		"L5_SWAGGER_GENERATE_ALWAYS":    "true",
		"L5_SWAGGER_GENERATE_YAML_COPY": "true",
		"L5_FORMAT_TO_USE_FOR_DOCS":     "yaml",
	}))
	res := client.Get("/docs").AssertOK().AssertHeader("Content-Type", "application/yaml").AssertHeader("Content-Disposition", "inline")
	if !strings.HasPrefix(res.Body, "openapi: ") {
		t.Errorf("got %.100s", res.Body)
	}
	client.Get("/api/documentation").AssertOK().AssertSee(`"url":"http://example.com/docs?api-docs.yaml"`)
}

func TestSwaggerUI(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.Title = "Shop <API>"
		doc.OperationsSort = "alpha"
		doc.ValidatorURL = "https://validator.swagger.io/validator"
		doc.AdditionalConfigURL = "https://shop.test/swagger-config.json"
	})
	res := client.Get("/api/documentation").AssertOK().AssertHeaderContains("Content-Type", "text/html")
	for _, want := range []string{
		"<title>Shop &lt;API&gt;</title>",
		`href="http://example.com/docs/asset/swagger-ui.css?v=`,
		`src="http://example.com/docs/asset/swagger-ui-bundle.js?v=`,
		`src="http://example.com/docs/asset/swagger-ui-standalone-preset.js?v=`,
		`const urls = [{"name":"Shop \u003cAPI\u003e","url":"http://example.com/docs?api-docs.json"}]`,
		`operationsSorter: "alpha",`,
		`configUrl: "https://shop.test/swagger-config.json",`,
		`validatorUrl: "https://validator.swagger.io/validator",`,
		`oauth2RedirectUrl: "http://example.com/api/oauth2-callback",`,
		`docExpansion : "none",`,
		`filter:  true ,`,
		`persistAuthorization:  false ,`,
	} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the page doesn't contain %s", want)
		}
	}
	for _, missing := range []string{"dark-mode", "initOAuth"} {
		if strings.Contains(res.Body, missing) {
			t.Errorf("the page contains %s", missing)
		}
	}
}

func TestSwaggerUISettingsFromTheEnvironment(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.AdditionalConfigURL = "javascript:alert(1)"
		doc.SecurityDefinitions.SecuritySchemes["passport"] = &openapi.SecurityScheme{
			Type:  "oauth2",
			Flows: &openapi.OAuthFlows{Password: &openapi.OAuthFlow{TokenURL: "/oauth/token", Scopes: map[string]string{}}},
		}
		doc.UI.Authorization.OAuth2.UsePKCEWithAuthorizationCodeGrant = true
	}, laraveltest.Env(map[string]string{
		"L5_SWAGGER_UI_DARK_MODE":             "true",
		"L5_SWAGGER_UI_DOC_EXPANSION":         "list",
		"L5_SWAGGER_UI_FILTERS":               "false",
		"L5_SWAGGER_UI_PERSIST_AUTHORIZATION": "true",
		"L5_SWAGGER_USE_ABSOLUTE_PATH":        "false",
	}))
	res := client.Get("/api/documentation").AssertOK()
	for _, want := range []string{
		`<body id="dark-mode">`,
		"#dark-mode .scheme-container",
		`docExpansion : "list",`,
		`filter:  false ,`,
		`persistAuthorization:  true ,`,
		`configUrl:  null ,`,
		"usePkceWithAuthorizationCodeGrant:  true",
		`href="/docs/asset/swagger-ui.css?v=`,
		`"url":"/docs?api-docs.json"`,
		`oauth2RedirectUrl: "/api/oauth2-callback"`,
	} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the page doesn't contain %s", want)
		}
	}
}

func TestSwaggerUIAssets(t *testing.T) {
	client := newApp(t, nil)
	cases := map[string]string{
		"swagger-ui.css":                  "text/css",
		"swagger-ui-bundle.js":            "application/javascript",
		"swagger-ui-standalone-preset.js": "application/javascript",
		"swagger-ui.js":                   "application/javascript",
		"favicon-16x16.png":               "image/png",
		"favicon-32x32.png":               "image/png",
		"oauth2-redirect.js":              "application/javascript",
	}
	for asset, contentType := range cases {
		client.Get("/docs/asset/"+asset).AssertOK().
			AssertHeader("Content-Type", contentType).
			AssertHeaderContains("Cache-Control", "max-age=31536000").
			AssertHeaderPresent("Expires")
	}
	client.Get("/docs/asset/LICENSE").AssertNotFound()
	client.Get("/docs/asset/swagger-ui.js.map").AssertNotFound()
	client.Get("/docs/asset/..%2fswagger.go").AssertNotFound()
}

func TestSwaggerUIAssetsFromADirectory(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).Paths.SwaggerUIAssetsPath = "public/swagger"
	})
	dir := config.From(client.Context()).App.PublicPath("swagger")
	assertCause(t, client.Get("/docs/asset/swagger-ui.css").AssertNotFound(), "Swagger UI asset not found")
	client.Get("/api/documentation").AssertInternalServerError()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, asset := range []string{"swagger-ui.css", "favicon-32x32.png", "favicon-16x16.png", "swagger-ui-bundle.js", "swagger-ui-standalone-preset.js"} {
		if err := os.WriteFile(filepath.Join(dir, asset), []byte("/* own "+asset+" */"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if body := client.Get("/docs/asset/swagger-ui.css").AssertOK().Body; body != "/* own swagger-ui.css */" {
		t.Errorf("got %q", body)
	}
	client.Get("/api/documentation").AssertOK()
}

func TestTheOAuth2Callback(t *testing.T) {
	client := newApp(t, nil)
	res := client.Get("/api/oauth2-callback").AssertOK().AssertHeaderContains("Content-Type", "text/html")
	if !strings.Contains(res.Body, `<script src="http://example.com/docs/asset/oauth2-redirect.js?v=`) {
		t.Errorf("the redirect page doesn't load its script from the asset route:\n%s", res.Body)
	}
}

func TestRouteNames(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) { cfg.Add("admin") })
	ctx := client.Context()
	for _, name := range []string{"api", "docs", "asset", "oauth2_callback"} {
		for _, doc := range []string{"default", "admin"} {
			if !urls.Has(ctx, "l5-swagger."+doc+"."+name) {
				t.Errorf("there's no route l5-swagger.%s.%s", doc, name)
			}
		}
	}
	link, err := urls.Route(ctx, "l5-swagger.admin.api")
	if err != nil || link != "http://localhost/api/documentation/admin" {
		t.Errorf("got %q, %v", link, err)
	}

	res := client.Get("/api/documentation/admin").AssertOK()
	for _, want := range []string{
		`[{"name":"L5 Swagger UI","url":"http://example.com/docs?api-docs.json"},{"name":"admin","url":"http://example.com/docs/admin?api-docs-admin.json"}]`,
		`"urls.primaryName": "admin"`,
		`oauth2RedirectUrl: "http://example.com/api/oauth2-callback/admin"`,
	} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the admin page doesn't contain %s", want)
		}
	}
}

func TestRoutesCanBeLeftOut(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.Routes.OAuth2Callback = ""
		doc.Routes.Docs = ""
	})
	client.Get("/api/oauth2-callback").AssertNotFound()
	client.Get("/docs").AssertNotFound()
	client.Get("/docs/asset/swagger-ui.css").AssertNotFound()
	if urls.Has(client.Context(), "l5-swagger.default.docs") {
		t.Error("the docs route is named")
	}
}

type deny struct{ status int }

func (d deny) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Key") != "secret" {
		return web.Abort(d.status)
	}

	return next(r)
}

func TestMiddlewareKeepsTheDocumentationPrivate(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.Routes.Middleware.API = []web.Middleware{deny{http.StatusUnauthorized}}
		doc.Routes.Middleware.Docs = []web.Middleware{deny{http.StatusForbidden}}
		doc.Routes.Middleware.Asset = []web.Middleware{deny{http.StatusPaymentRequired}}
		doc.Routes.Middleware.OAuth2Callback = []web.Middleware{deny{http.StatusTeapot}}
	}, laraveltest.Env(map[string]string{"L5_SWAGGER_GENERATE_ALWAYS": "true"}))

	client.Get("/api/documentation").AssertUnauthorized()
	client.Get("/docs").AssertForbidden()
	client.Get("/docs/asset/swagger-ui.css").AssertPaymentRequired()
	client.Get("/api/oauth2-callback").AssertStatus(http.StatusTeapot)

	allowed := client.WithHeader("X-Key", "secret")
	allowed.Get("/api/documentation").AssertOK()
	allowed.Get("/docs").AssertOK()
	allowed.Get("/docs/asset/swagger-ui.css").AssertOK()
	allowed.Get("/api/oauth2-callback").AssertOK()
}

func TestGroupOptions(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		doc := cfg.Documentation(cfg.Default)
		doc.Routes.Group = swagger.GroupOptions{Prefix: "internal", Middleware: []web.Middleware{deny{http.StatusUnauthorized}}}
	})
	client.Get("/api/documentation").AssertNotFound()
	client.Get("/internal/api/documentation").AssertUnauthorized()
	res := client.WithHeader("X-Key", "secret").Get("/internal/api/documentation").AssertOK()
	if !strings.Contains(res.Body, "http://example.com/internal/docs/asset/swagger-ui.css") {
		t.Error("the assets aren't under the prefix")
	}

	domains := newApp(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).Routes.Group.Domain = "docs.shop.test"
	})
	domains.Get("/api/documentation").AssertNotFound()
	domains.Get("http://docs.shop.test/api/documentation").AssertOK().AssertSee("http://docs.shop.test/docs/asset/swagger-ui.css")
}

// assertCause checks the error a response was rendered from, which a
// production error page doesn't show.
func assertCause(t *testing.T, res *webtest.Response, text string) {
	t.Helper()
	if res.Cause == nil || !strings.Contains(res.Cause.Error(), text) {
		t.Errorf("the response's error is %v, want one containing %q", res.Cause, text)
	}
}
