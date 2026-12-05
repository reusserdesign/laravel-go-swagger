package swagger_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	swagger "github.com/reusserdesign/laravel-go-swagger"
	"github.com/reusserdesign/laravel-go-swagger/internal/shop"
)

// User is a model the tests describe routes with.
type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name" description:"The user's name"`
	Email string `json:"email" format:"email"`
}

// StoreUser is a new user.
type StoreUser struct {
	Name  string `json:"name" min:"1" max:"255"`
	Email string `json:"email"`
}

// ListUsers is the query of the users list.
type ListUsers struct {
	Search string `query:"search" description:"Find users by name"`
	Page   int    `json:"page" required:"true"`
}

func ok(r *web.Request) *web.Response { return web.Text("ok") }

func storeUser(r *web.Request) *web.Response { return web.Created(User{}) }

// shopDir is the annotated package's directory.
func shopDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("internal", "shop"))
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

// routes are the application's: an API with annotated handlers, described
// handlers, and undocumented ones, and a web page.
func routes() laravel.Routes {
	handlers := &shop.Handlers{}

	return laravel.Routes{
		Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/", ok).Name("home")
		},
		API: func(route *routing.Router, _ *config.Config) {
			route.Get("/orders", shop.IndexOrders).Name("orders.index")
			route.Post("/orders", handlers.StoreOrder).Name("orders.store")
			route.Get("/orders/{order}", shop.ShowOrder).Name("orders.show")
			route.Get("/health", ok)
			route.Get("/users", ok).Name("users.index")
			route.Post("/users", storeUser).Name("users.store")
			route.Match([]string{"PUT", "PATCH"}, "/users/{user}", ok).Name("users.update")
			route.Delete("/users/{user:email}", ok)
			route.Get("/files/{path...}", ok)
		},
	}
}

// newApp returns a test application with the package installed, its base
// path a temporary directory, reading the annotations of internal/shop.
func newApp(t testing.TB, configure func(cfg *swagger.Config), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	base := t.TempDir()
	dir := shopDir(t)
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"APP_BASE_PATH": base,
		"APP_NAME":      "Shop",
		"APP_URL":       "http://localhost",
	})}, with...)

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{swagger.New(func(cfg *swagger.Config) {
			for _, doc := range cfg.Documentations {
				doc.Paths.Annotations = []string{dir}
			}
			if configure != nil {
				configure(cfg)
			}
		})},
		Routes: routes(),
	}, with...)
}

// document reads a generated JSON document as plain values.
func document(t testing.TB, body []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("the document isn't JSON: %v\n%s", err, body)
	}

	return doc
}

// at returns the value at a path of keys in a decoded document.
func at(t testing.TB, value any, keys ...string) any {
	t.Helper()
	for i, key := range keys {
		object, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("%v isn't an object at %v", value, keys[:i])
		}
		if value, ok = object[key]; !ok {
			t.Fatalf("there's no %q at %v in %v", key, keys[:i], object)
		}
	}

	return value
}

func readFile(t testing.TB, path string) []byte {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return body
}

// withAPIRoutes adds API routes to the application's.
func withAPIRoutes(add func(route *routing.Router)) laraveltest.Option {
	return laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		own := options.Routes.API
		options.Routes.API = func(route *routing.Router, cfg *config.Config) {
			own(route, cfg)
			add(route)
		}
	})
}
