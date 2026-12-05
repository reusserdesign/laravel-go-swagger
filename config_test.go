package swagger_test

import (
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	swagger "github.com/reusserdesign/laravel-go-swagger"
)

func TestSettingsFromTheEnvironment(t *testing.T) {
	client := newApp(t, nil, laraveltest.Env(map[string]string{
		"L5_SWAGGER_USE_ABSOLUTE_PATH":        "false",
		"L5_SWAGGER_UI_ASSETS_PATH":           "public/swagger",
		"L5_FORMAT_TO_USE_FOR_DOCS":           "yaml",
		"L5_SWAGGER_BASE_PATH":                "/v1",
		"L5_SWAGGER_OPEN_API_SPEC_VERSION":    "3.1.0",
		"L5_SWAGGER_GENERATE_ALWAYS":          "true",
		"L5_SWAGGER_GENERATE_YAML_COPY":       "true",
		"L5_SWAGGER_OPERATIONS_SORT":          "method",
		"L5_SWAGGER_UI_DARK_MODE":             "true",
		"L5_SWAGGER_UI_DOC_EXPANSION":         "full",
		"L5_SWAGGER_UI_FILTERS":               "false",
		"L5_SWAGGER_UI_PERSIST_AUTHORIZATION": "true",
		"L5_SWAGGER_CONST_HOST":               "https://shop.test",
	}))
	cfg := swagger.From(client.Context()).Config()
	doc := cfg.Documentation("default")
	if cfg.Default != "default" || doc == nil || len(cfg.Documentations) != 1 {
		t.Fatalf("got %+v", cfg)
	}

	checks := map[string][2]any{
		"Title":               {doc.Title, "L5 Swagger UI"},
		"Routes.API":          {doc.Routes.API, "api/documentation"},
		"Routes.Docs":         {doc.Routes.Docs, "docs"},
		"Routes.OAuth2":       {doc.Routes.OAuth2Callback, "api/oauth2-callback"},
		"UseAbsolutePath":     {doc.Paths.UseAbsolutePath, false},
		"SwaggerUIAssetsPath": {doc.Paths.SwaggerUIAssetsPath, "public/swagger"},
		"DocsJSON":            {doc.Paths.DocsJSON, "api-docs.json"},
		"DocsYAML":            {doc.Paths.DocsYAML, "api-docs.yaml"},
		"Format":              {doc.Paths.FormatToUseForDocs, "yaml"},
		"Docs":                {doc.Paths.Docs, config.From(client.Context()).App.StoragePath("api-docs")},
		"Base":                {doc.Paths.Base, "/v1"},
		"Pattern":             {doc.ScanOptions.Pattern, "*.go"},
		"Version":             {doc.ScanOptions.OpenAPISpecVersion, "3.1.0"},
		"GenerateAlways":      {doc.GenerateAlways, true},
		"GenerateYAMLCopy":    {doc.GenerateYAMLCopy, true},
		"OperationsSort":      {doc.OperationsSort, "method"},
		"DarkMode":            {doc.UI.Display.DarkMode, true},
		"DocExpansion":        {doc.UI.Display.DocExpansion, "full"},
		"Filter":              {doc.UI.Display.Filter, false},
		"Persist":             {doc.UI.Authorization.PersistAuthorization, true},
		"Constant":            {doc.Constants["L5_SWAGGER_CONST_HOST"], "https://shop.test"},
	}
	for name, check := range checks {
		if check[0] != check[1] {
			t.Errorf("%s: got %v, want %v", name, check[0], check[1])
		}
	}
	if len(doc.ScanOptions.Routes) != 1 || doc.ScanOptions.Routes[0] != "/api" {
		t.Errorf("ScanOptions.Routes: got %v", doc.ScanOptions.Routes)
	}
}

func TestTheDefaults(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{swagger.New()}})
	doc := swagger.From(client.Context()).Config().Documentation("default")
	if !doc.Paths.UseAbsolutePath || doc.Paths.FormatToUseForDocs != "json" || doc.ScanOptions.OpenAPISpecVersion != "3.0.0" ||
		doc.UI.Display.DocExpansion != "none" || !doc.UI.Display.Filter || doc.GenerateAlways || doc.Constants["L5_SWAGGER_CONST_HOST"] != "http://my-default-host.com" ||
		len(doc.Paths.Annotations) != 1 || doc.Paths.Annotations[0] != "app" {
		t.Errorf("got %+v", doc)
	}
}

func TestAddCopiesTheDefaults(t *testing.T) {
	var admin *swagger.Documentation
	client := newApp(t, func(cfg *swagger.Config) {
		cfg.Documentation(cfg.Default).Constants["MINE"] = "default only"
		admin = cfg.Add("admin", func(doc *swagger.Documentation) { doc.Paths.Annotations = nil })
		cfg.Add("blank", func(doc *swagger.Documentation) { doc.Routes.OAuth2Callback = "" })
		cfg.Add("admin", func(doc *swagger.Documentation) { doc.Title = "Admin" })
	}, laraveltest.Env(map[string]string{"L5_SWAGGER_UI_DARK_MODE": "true"}))
	cfg := swagger.From(client.Context()).Config()

	if len(cfg.Documentations) != 3 || cfg.Documentations[1].Name != "admin" || cfg.Documentations[1].Title != "Admin" {
		t.Fatalf("adding admin again didn't replace it: %+v", cfg.Documentations)
	}
	if admin.Title != "" || admin.Routes.API != "api/documentation/admin" || admin.Routes.Docs != "docs/admin" || admin.Paths.DocsJSON != "api-docs-admin.json" {
		t.Errorf("got %+v", admin)
	}
	replaced := cfg.Documentation("admin")
	if !replaced.UI.Display.DarkMode || replaced.Paths.Annotations[0] != "app" {
		t.Errorf("the environment's defaults weren't copied: %+v", replaced)
	}
	if _, ok := replaced.Constants["MINE"]; ok {
		t.Error("a documentation shares the default documentation's constants")
	}
	if cfg.Documentation("blank").Routes.OAuth2Callback != "" {
		t.Error("an empty route got the name appended")
	}
	if cfg.Documentation("missing") != nil {
		t.Error("found a missing documentation")
	}
}

func TestSettingsThatCantWorkStopTheApplication(t *testing.T) {
	cases := map[string]struct {
		env       map[string]string
		configure func(cfg *swagger.Config)
		want      string
	}{
		"format":    {env: map[string]string{"L5_FORMAT_TO_USE_FOR_DOCS": "xml"}, want: "not json or yaml"},
		"version":   {env: map[string]string{"L5_SWAGGER_OPEN_API_SPEC_VERSION": "2.0"}, want: "not 3.0.x or 3.1.x"},
		"expansion": {env: map[string]string{"L5_SWAGGER_UI_DOC_EXPANSION": "all"}, want: "not list, full or none"},
		"sort":      {env: map[string]string{"L5_SWAGGER_OPERATIONS_SORT": "random"}, want: "not alpha or method"},
		"default":   {configure: func(cfg *swagger.Config) { cfg.Default = "missing" }, want: `the default documentation "missing"`},
		"duplicate": {configure: func(cfg *swagger.Config) {
			cfg.Documentations = append(cfg.Documentations, cfg.Documentations[0])
		}, want: "two documentations"},
		"unnamed":  {configure: func(cfg *swagger.Config) { cfg.Add("x").Name = "" }, want: "has no name"},
		"slash":    {configure: func(cfg *swagger.Config) { cfg.Add("a/b") }, want: "slashes"},
		"docs dir": {configure: func(cfg *swagger.Config) { cfg.Documentation("default").Paths.Docs = "" }, want: "docs directory is empty"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			configure := c.configure
			if configure == nil {
				configure = func(*swagger.Config) {}
			}
			env := map[string]string{"APP_ENV": "testing"}
			for key, value := range c.env {
				env[key] = value
			}
			_, err := laravel.New(laravel.Options{
				Config:   laraveltest.Config(),
				Env:      config.NewEnv(env),
				Packages: []laravel.Package{swagger.New(configure)},
			})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}
