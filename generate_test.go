package swagger_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	swagger "github.com/reusserdesign/laravel-go-swagger"
	"github.com/reusserdesign/laravel-go-swagger/openapi"
)

func build(t *testing.T, configure func(cfg *swagger.Config)) map[string]any {
	t.Helper()
	client := newApp(t, configure)
	spec, err := swagger.From(client.Context()).Build(client.Context(), "default")
	if err != nil {
		t.Fatal(err)
	}
	body, err := spec.JSON()
	if err != nil {
		t.Fatal(err)
	}

	return document(t, body)
}

func TestTheDocumentComesFromAnnotations(t *testing.T) {
	doc := build(t, nil)

	if got := at(t, doc, "openapi"); got != "3.0.0" {
		t.Errorf("openapi: got %v", got)
	}
	info := at(t, doc, "info").(map[string]any)
	if info["title"] != "Shop API" || info["version"] != "2.0" || info["description"] != "The shop's API." {
		t.Errorf("info: got %v", info)
	}
	if got := at(t, doc, "info", "contact", "email"); got != "support@example.com" {
		t.Errorf("contact: got %v", got)
	}
	if got := at(t, doc, "info", "license", "name"); got != "MIT" {
		t.Errorf("license: got %v", got)
	}
	servers := at(t, doc, "servers").([]any)
	if len(servers) != 1 || at(t, servers[0], "url") != "http://my-default-host.com" || at(t, servers[0], "description") != "The shop" {
		t.Errorf("the server's constant wasn't replaced: %v", servers)
	}
	if got := at(t, doc, "tags").([]any); len(got) != 1 || at(t, got[0], "description") != "Orders placed in the shop" {
		t.Errorf("tags: got %v", got)
	}

	token := at(t, doc, "components", "securitySchemes", "Token")
	if !reflect.DeepEqual(token, map[string]any{"type": "apiKey", "in": "header", "name": "Authorization", "description": "A personal access token"}) {
		t.Errorf("the Token scheme: got %v", token)
	}
	if got := at(t, doc, "components", "securitySchemes", "Passport", "flows", "authorizationCode", "scopes"); !reflect.DeepEqual(got, map[string]any{"orders:read": "Read your orders"}) {
		t.Errorf("the Passport scopes: got %v", got)
	}

	// A function handler, a method value, and a free comment naming its
	// route.
	index := at(t, doc, "paths", "/api/orders", "get")
	if at(t, index, "summary") != "List orders" || at(t, index, "operationId") != "orders.index" {
		t.Errorf("GET /api/orders: got %v", index)
	}
	if got := at(t, index, "security"); !reflect.DeepEqual(got, []any{map[string]any{"Token": []any{}}}) {
		t.Errorf("GET /api/orders security: got %v", got)
	}
	parameters := at(t, index, "parameters").([]any)
	if len(parameters) != 2 || !reflect.DeepEqual(at(t, parameters[0], "schema", "enum"), []any{"pending", "shipped"}) ||
		at(t, parameters[1], "schema", "minimum") != 1.0 || at(t, parameters[1], "schema", "default") != 1.0 {
		t.Errorf("GET /api/orders parameters: got %v", parameters)
	}
	if got := at(t, index, "responses", "200", "content", "application/json", "schema", "items", "$ref"); got != "#/components/schemas/Order" {
		t.Errorf("GET /api/orders response: got %v", got)
	}

	store := at(t, doc, "paths", "/api/orders", "post")
	if at(t, store, "summary") != "Place an order" || at(t, store, "requestBody", "required") != true {
		t.Errorf("POST /api/orders: got %v", store)
	}
	if got := at(t, store, "requestBody", "content", "application/json", "schema", "$ref"); got != "#/components/schemas/StoreOrder" {
		t.Errorf("the body: got %v", got)
	}
	if got := at(t, store, "responses", "201", "headers", "Location", "description"); got != "The order's URL" {
		t.Errorf("the Location header: got %v", got)
	}
	if got := at(t, store, "responses", "422", "description"); got != "Unprocessable Entity" {
		t.Errorf("a response without a description: got %v", got)
	}
	if got := at(t, store, "security"); !reflect.DeepEqual(got, []any{map[string]any{"Passport": []any{"orders:read"}}}) {
		t.Errorf("POST /api/orders security: got %v", got)
	}

	show := at(t, doc, "paths", "/api/orders/{order}", "get")
	if at(t, show, "deprecated") != true || at(t, show, "responses", "404", "description") != "Not Found" {
		t.Errorf("GET /api/orders/{order}: got %v", show)
	}
	if got := at(t, show, "parameters").([]any); len(got) != 1 || at(t, got[0], "schema", "type") != "integer" || at(t, got[0], "required") != true {
		t.Errorf("the order parameter: got %v", got)
	}

	health := at(t, doc, "paths", "/api/health", "get")
	if at(t, health, "summary") != "Check the shop's health" || at(t, health, "responses", "200", "description") != "ok" {
		t.Errorf("GET /api/health: got %v", health)
	}

	order := at(t, doc, "components", "schemas", "Order")
	if got := at(t, order, "required"); !reflect.DeepEqual(got, []any{"id", "status", "lines", "placed_at"}) {
		t.Errorf("Order required: got %v", got)
	}
	if got := at(t, order, "properties", "status"); !reflect.DeepEqual(got, map[string]any{"type": "string", "description": "Status is where the order is.", "enum": []any{"pending", "shipped"}}) {
		t.Errorf("Order status: got %v", got)
	}
	if got := at(t, order, "properties", "note", "nullable"); got != true {
		t.Errorf("Order note: got %v", got)
	}
	if got := at(t, doc, "components", "schemas", "Customer", "properties", "created_at", "format"); got != "date-time" {
		t.Errorf("an embedded struct's field: got %v", got)
	}
}

func TestRoutesAreDocumentedFromWhatTheRouterKnows(t *testing.T) {
	doc := build(t, nil)
	paths := at(t, doc, "paths").(map[string]any)

	for _, missing := range []string{"/", "/api/documentation", "/docs", "/docs/asset/{asset}", "/api/oauth2-callback", "/api/{fallback}"} {
		if _, ok := paths[missing]; ok {
			t.Errorf("%s is documented", missing)
		}
	}
	update := at(t, doc, "paths", "/api/users/{user}").(map[string]any)
	if at(t, update, "put", "operationId") != "users.update.put" || at(t, update, "patch", "operationId") != "users.update.patch" {
		t.Errorf("a route with two methods: got %v", update)
	}
	if _, ok := update["delete"]; !ok {
		t.Errorf("{user:email} isn't {user}: %v", update)
	}
	if got := at(t, update, "put", "parameters").([]any); len(got) != 1 || at(t, got[0], "name") != "user" || at(t, got[0], "in") != "path" {
		t.Errorf("the path parameter: got %v", got)
	}
	if got := at(t, doc, "paths", "/api/files/{path}", "get", "responses", "200", "description"); got != "OK" {
		t.Errorf("{path...}: got %v", got)
	}
	if _, ok := at(t, doc, "paths", "/api/users").(map[string]any)["head"]; ok {
		t.Error("a GET route's HEAD is documented")
	}
}

func TestDescribedOperations(t *testing.T) {
	doc := build(t, func(cfg *swagger.Config) {
		api := cfg.Documentation(cfg.Default)
		api.Describe(storeUser, swagger.Operation{
			Summary:   "Create a user",
			Tags:      []string{"users"},
			Body:      StoreUser{},
			Responses: map[int]swagger.Response{201: {Body: User{}}, 422: {Description: "Invalid"}, 0: {Body: &openapi.Schema{Type: "object"}}},
			Security:  swagger.NoSecurity,
		})
		api.Describe("get /api/users", swagger.Operation{Query: ListUsers{}, Responses: map[int]swagger.Response{200: {Body: []User{}}}})
		api.Describe("orders.store", swagger.Operation{Summary: "Order something", Parameters: []openapi.Parameter{{Name: "X-Idempotency-Key", In: "header", Schema: &openapi.Schema{Type: "string"}}}})
		api.Describe("users.update", swagger.Operation{OperationID: "updateUser", Body: reflect.TypeFor[StoreUser](), BodyContentType: "application/merge-patch+json"})
		api.Describe(web.Handler(ok), swagger.Operation{Description: "Answers ok"})
		api.Describe("users.update", swagger.Operation{OperationID: "replacedUpdate", Customize: func(op *openapi.Operation) { op.Summary = "Customized" }})
	})

	store := at(t, doc, "paths", "/api/users", "post")
	if at(t, store, "summary") != "Create a user" || !reflect.DeepEqual(at(t, store, "tags"), []any{"users"}) {
		t.Errorf("POST /api/users: got %v", store)
	}
	if got := at(t, store, "security"); !reflect.DeepEqual(got, []any{}) {
		t.Errorf("NoSecurity: got %v", got)
	}
	if got := at(t, store, "responses", "422", "description"); got != "Invalid" {
		t.Errorf("422: got %v", got)
	}
	if got := at(t, store, "responses", "default", "content", "application/json", "schema", "type"); got != "object" {
		t.Errorf("the default response: got %v", got)
	}
	if got := at(t, doc, "components", "schemas", "User", "properties", "email", "format"); got != "email" {
		t.Errorf("the User component: got %v", got)
	}

	index := at(t, doc, "paths", "/api/users", "get")
	parameters := at(t, index, "parameters").([]any)
	if len(parameters) != 2 || at(t, parameters[0], "name") != "search" || at(t, parameters[0], "description") != "Find users by name" ||
		at(t, parameters[1], "name") != "page" || at(t, parameters[1], "required") != true {
		t.Errorf("the query: got %v", parameters)
	}
	if got := at(t, index, "responses", "200", "content", "application/json", "schema", "items", "$ref"); got != "#/components/schemas/User" {
		t.Errorf("a list: got %v", got)
	}

	// A description overrides an annotation's fields, and keeps the rest.
	order := at(t, doc, "paths", "/api/orders", "post")
	if at(t, order, "summary") != "Order something" || at(t, order, "description") != "Places an order for the signed-in customer." {
		t.Errorf("POST /api/orders: got %v", order)
	}
	if got := at(t, order, "parameters").([]any); len(got) != 1 || at(t, got[0], "in") != "header" {
		t.Errorf("the added header: got %v", got)
	}

	update := at(t, doc, "paths", "/api/users/{user}", "patch")
	if at(t, update, "operationId") != "replacedUpdate" || at(t, update, "summary") != "Customized" {
		t.Errorf("describing again: got %v", update)
	}
	if _, ok := update.(map[string]any)["requestBody"]; ok {
		t.Errorf("the first description was kept: %v", update)
	}
	if got := at(t, doc, "paths", "/api/health", "get", "description"); got != "Answers ok" {
		t.Errorf("a handler for several routes: got %v", got)
	}
	if got := at(t, doc, "paths", "/api/files/{path}", "get", "description"); got != "Answers ok" {
		t.Errorf("a handler for several routes: got %v", got)
	}
}

func TestDescribeRejectsOtherValues(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Describe took a number")
		}
	}()
	(&swagger.Documentation{}).Describe(42, swagger.Operation{})
}

func TestScanOptionsRoutesChoosesUndocumentedRoutes(t *testing.T) {
	doc := build(t, func(cfg *swagger.Config) {
		api := cfg.Documentation(cfg.Default)
		api.ScanOptions.Routes = nil
		api.Paths.Annotations = nil
		api.Describe("home", swagger.Operation{Summary: "Home"})
	})
	paths := at(t, doc, "paths").(map[string]any)
	if len(paths) != 1 || at(t, paths, "/", "get", "summary") != "Home" {
		t.Errorf("got %v, want only the described route", paths)
	}
	if got := at(t, doc, "info", "title"); got != "Shop" {
		t.Errorf("without annotations the title is APP_NAME: got %v", got)
	}
	if got := at(t, doc, "info", "version"); got != "1.0.0" {
		t.Errorf("got version %v", got)
	}

	all := build(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).ScanOptions.Routes = []string{"/"}
	})
	if _, ok := at(t, all, "paths").(map[string]any)["/"]; !ok {
		t.Error("the prefix / leaves out the home page")
	}
}

func TestARouteForAnyMethod(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).Describe("webhooks", swagger.Operation{Method: "post", Summary: "Webhook"})
	}, withAPIRoutes(func(route *routing.Router) {
		route.Any("/webhooks", ok).Name("webhooks")
		route.Any("/anything", ok)
	}))
	spec, err := swagger.From(client.Context()).Build(client.Context(), "default")
	if err != nil {
		t.Fatal(err)
	}
	if spec.Paths["/api/webhooks"] == nil || spec.Paths["/api/webhooks"].Post == nil || spec.Paths["/api/webhooks"].Post.Summary != "Webhook" {
		t.Errorf("got %+v", spec.Paths["/api/webhooks"])
	}
	if spec.Paths["/api/anything"] != nil {
		t.Error("a route for any method without a description is documented")
	}
}

func TestSecurityDefinitionsServersAndProcessors(t *testing.T) {
	var processed bool
	doc := build(t, func(cfg *swagger.Config) {
		api := cfg.Documentation(cfg.Default)
		api.Paths.Base = "/v1"
		api.Servers = []openapi.Server{{URL: "https://api.shop.test"}}
		api.Info = openapi.Info{Title: "Configured"}
		api.Tags = []openapi.Tag{{Name: "orders", Description: "Replaced"}, {Name: "users"}}
		api.SecurityDefinitions.SecuritySchemes["Token"] = &openapi.SecurityScheme{Type: "http", Scheme: "bearer"}
		api.SecurityDefinitions.SecuritySchemes["sanctum"] = &openapi.SecurityScheme{Type: "apiKey", Name: "Authorization", In: "header"}
		api.SecurityDefinitions.Security = []openapi.SecurityRequirement{{}, {"sanctum": {}}}
		api.ScanOptions.Processors = []swagger.Processor{func(_ context.Context, doc *openapi.Document) error {
			processed = true
			// Processors run before the configured schemes are added.
			if doc.Components.SecuritySchemes["sanctum"] != nil {
				t.Error("the configured schemes were added before the processors ran")
			}
			doc.Info.Description = "Processed"

			return nil
		}}
	})
	if !processed {
		t.Fatal("the processor didn't run")
	}

	servers := at(t, doc, "servers").([]any)
	var urls []string
	for _, server := range servers {
		urls = append(urls, at(t, server, "url").(string))
	}
	if got := strings.Join(urls, " "); got != "http://my-default-host.com https://api.shop.test /v1" {
		t.Errorf("servers: got %s", got)
	}
	if at(t, doc, "info", "title") != "Configured" || at(t, doc, "info", "version") != "2.0" || at(t, doc, "info", "description") != "Processed" {
		t.Errorf("info: got %v", at(t, doc, "info"))
	}
	tags := at(t, doc, "tags").([]any)
	if len(tags) != 2 || at(t, tags[0], "description") != "Replaced" {
		t.Errorf("tags: got %v", tags)
	}
	if got := at(t, doc, "components", "securitySchemes", "Token"); !reflect.DeepEqual(got, map[string]any{"type": "http", "scheme": "bearer"}) {
		t.Errorf("a configured scheme doesn't replace an annotated one: %v", got)
	}
	if got := at(t, doc, "security"); !reflect.DeepEqual(got, []any{map[string]any{"sanctum": []any{}}}) {
		t.Errorf("security: got %v", got)
	}
}

func TestAProcessorsErrorStopsTheBuild(t *testing.T) {
	broken := errors.New("broken")
	client := newApp(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).ScanOptions.Processors = []swagger.Processor{func(context.Context, *openapi.Document) error { return broken }}
	})
	if _, err := swagger.From(client.Context()).Build(client.Context(), "default"); !errors.Is(err, broken) {
		t.Errorf("got %v, want the processor's error", err)
	}
	client.Command("l5-swagger:generate").AssertFailed()
}

func TestOpenAPI31(t *testing.T) {
	client := newApp(t, nil, laraveltest.Env(map[string]string{"L5_SWAGGER_OPEN_API_SPEC_VERSION": "3.1.0"}))
	docs := swagger.From(client.Context())
	if err := docs.Generate(client.Context(), "default"); err != nil {
		t.Fatal(err)
	}
	doc := document(t, readFile(t, filepath.Join(docs.Config().Documentation("default").Paths.Docs, "api-docs.json")))
	if at(t, doc, "openapi") != "3.1.0" {
		t.Errorf("got %v", at(t, doc, "openapi"))
	}
	if got := at(t, doc, "components", "schemas", "Order", "properties", "note", "type"); !reflect.DeepEqual(got, []any{"string", "null"}) {
		t.Errorf("a nullable property: got %v", got)
	}
}

func TestUnknownDocumentation(t *testing.T) {
	client := newApp(t, nil)
	docs := swagger.From(client.Context())
	if _, err := docs.Build(client.Context(), "missing"); !errors.Is(err, swagger.ErrUnknownDocumentation) {
		t.Errorf("Build: got %v", err)
	}
	if err := docs.Generate(client.Context(), "missing"); !errors.Is(err, swagger.ErrUnknownDocumentation) {
		t.Errorf("Generate: got %v", err)
	}
}

func TestGenerateNeedsAWritableDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	client := newApp(t, func(cfg *swagger.Config) { cfg.Documentation(cfg.Default).Paths.Docs = file })
	if err := swagger.From(client.Context()).Generate(client.Context(), "default"); err == nil || !strings.Contains(err.Error(), "isn't a directory") {
		t.Errorf("got %v", err)
	}
}

func TestRelativePathsResolveAgainstTheBasePath(t *testing.T) {
	client := newApp(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).Paths.Docs = "public/docs"
	})
	if err := swagger.From(client.Context()).Generate(client.Context(), "default"); err != nil {
		t.Fatal(err)
	}
	readFile(t, filepath.Join(config.From(client.Context()).App.BasePath, "public", "docs", "api-docs.json"))
}
