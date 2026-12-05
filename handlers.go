package swagger

import (
	"crypto/md5"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// dist is swagger-ui-dist's files (Apache-2.0, see dist/LICENSE).
//
//go:embed dist
var dist embed.FS

// assets are the files of Swagger UI that the asset route serves, as
// swagger_ui_dist_path allows.
var assets = []string{
	"favicon-16x16.png",
	"favicon-32x32.png",
	"oauth2-redirect.html",
	"oauth2-redirect.js",
	"swagger-ui-bundle.js",
	"swagger-ui-standalone-preset.js",
	"swagger-ui.css",
	"swagger-ui.js",
}

// ErrAssetNotAllowed is returned for a file that isn't one of Swagger UI's
// assets.
var ErrAssetNotAllowed = errors.New("swagger: this L5 Swagger asset is not allowed")

var embeddedHashes sync.Map

// readAsset returns one of Swagger UI's assets, from SwaggerUIAssetsPath
// when it's set and from the embedded copy otherwise.
func (d *Docs) readAsset(doc *Documentation, name string) ([]byte, error) {
	if !slices.Contains(assets, name) {
		return nil, fmt.Errorf("%w: %s", ErrAssetNotAllowed, name)
	}
	if doc.Paths.SwaggerUIAssetsPath == "" {
		return dist.ReadFile("dist/" + name)
	}
	dir := d.resolve([]string{doc.Paths.SwaggerUIAssetsPath})[0]
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return nil, fmt.Errorf("swagger: Swagger UI asset not found at %q: %w", filepath.Join(dir, name), err)
	}

	return body, nil
}

// assetURL returns the URL of one of Swagger UI's assets, with a hash of it
// that changes when it does, as l5_swagger_asset does.
func (d *Docs) assetURL(r *web.Request, doc *Documentation, name string) (string, error) {
	var hash string
	if cached, ok := embeddedHashes.Load(name); ok && doc.Paths.SwaggerUIAssetsPath == "" {
		hash = cached.(string)
	} else {
		body, err := d.readAsset(doc, name)
		if err != nil {
			return "", err
		}
		sum := md5.Sum(body)
		hash = hex.EncodeToString(sum[:])
		if doc.Paths.SwaggerUIAssetsPath == "" {
			embeddedHashes.Store(name, hash)
		}
	}
	link, err := routeURL(r, doc, "asset", "asset", name)
	if err != nil {
		return "", err
	}

	return link + "?v=" + hash, nil
}

// routeURL returns the URL of one of a documentation's routes, absolute when
// UseAbsolutePath is set.
func routeURL(r *web.Request, doc *Documentation, route string, params ...any) (string, error) {
	link, err := urls.Route(r, "l5-swagger."+doc.Name+"."+route, params...)
	if err != nil || doc.Paths.UseAbsolutePath {
		return link, err
	}
	parsed, err := url.Parse(link)
	if err != nil {
		return "", err
	}

	return parsed.RequestURI(), nil
}

// docsURL returns the URL Swagger UI loads a documentation's document from:
// the docs route, with the file's name as its query, as L5-Swagger links it.
func docsURL(r *web.Request, doc *Documentation) (string, error) {
	link, err := routeURL(r, doc, "docs")
	if err != nil {
		return "", err
	}
	file := doc.Paths.DocsJSON
	if doc.Paths.FormatToUseForDocs == "yaml" && doc.Paths.DocsYAML != "" {
		file = doc.Paths.DocsYAML
	}

	return link + "?" + url.QueryEscape(file), nil
}

// docs answers the docs route with the document, built first when
// GenerateAlways is set.
func (d *Docs) docs(doc *Documentation) web.Handler {
	return func(r *web.Request) *web.Response {
		path := filepath.Join(d.docsDir(doc), filepath.Base(doc.docsFile()))
		if doc.GenerateAlways {
			if production(d.app) {
				slog.WarnContext(r, "L5-Swagger: generate_always is enabled in production, which may impact performance")
			}
			if err := d.Generate(r, doc.Name); err != nil {
				slog.ErrorContext(r, err.Error(), "exception", err)

				return web.Abortf(http.StatusNotFound, "Unable to generate documentation file to: %q. Please make sure directory is writable. Error: %s", path, err)
			}
		}

		body, err := os.ReadFile(path)
		if err != nil {
			return web.Abortf(http.StatusNotFound, "Unable to locate documentation file at: %q", path)
		}
		if doc.Paths.FormatToUseForDocs == "yaml" {
			res := web.Text(string(body)).WithHeader("Content-Type", "application/yaml").WithHeader("Content-Disposition", "inline")

			return res
		}

		return web.Text(string(body)).WithHeader("Content-Type", "application/json")
	}
}

// asset answers the asset route with one of Swagger UI's files, cached for
// a year.
func (d *Docs) asset(doc *Documentation) web.Handler {
	return func(r *web.Request) *web.Response {
		name := r.PathValue("asset")
		body, err := d.readAsset(doc, name)
		if err != nil {
			return web.Abortf(http.StatusNotFound, "%s", err.Error())
		}

		contentType := "text/css"
		switch {
		case strings.HasSuffix(name, ".png"):
			contentType = "image/png"
		case strings.HasSuffix(name, ".js"):
			contentType = "application/javascript"
		case strings.HasSuffix(name, ".html"):
			contentType = "text/html; charset=utf-8"
		}

		return web.Text(string(body)).
			WithHeader("Content-Type", contentType).
			WithHeader("Cache-Control", "max-age=31536000, public, s-maxage=31536000").
			WithHeader("Expires", time.Now().Add(365*24*time.Hour).UTC().Format(http.TimeFormat))
	}
}

// oauth2Callback answers the OAuth 2 callback with Swagger UI's redirect
// page, its script loaded from the asset route.
func (d *Docs) oauth2Callback(doc *Documentation) web.Handler {
	return func(r *web.Request) *web.Response {
		body, err := d.readAsset(doc, "oauth2-redirect.html")
		if err != nil {
			return web.Abortf(http.StatusNotFound, "%s", err.Error())
		}
		page := string(body)
		if script, err := d.assetURL(r, doc, "oauth2-redirect.js"); err == nil {
			page = strings.Replace(page, `src="oauth2-redirect.js"`, `src="`+script+`"`, 1)
		}

		return web.HTML(page)
	}
}

// Page is the data the l5-swagger::index view renders Swagger UI with.
// Copy the view with laravel vendor:publish l5-swagger index to change it.
type Page struct {
	Documentation      string
	DocumentationTitle string
	// URLsToDocs are every documentation's title and document URL.
	URLsToDocs []DocsLink
	// Assets are the URLs of Swagger UI's files, by name.
	Assets               map[string]string
	OperationsSorter     any
	ConfigURL            any
	ValidatorURL         any
	OAuth2RedirectURL    string
	DarkMode             bool
	DocExpansion         string
	Filter               bool
	PersistAuthorization bool
	// OAuth2 is set when a security scheme uses OAuth 2, so the page sets
	// up its flows.
	OAuth2                            bool
	UsePKCEWithAuthorizationCodeGrant bool
	Config                            *Documentation
}

// DocsLink is a documentation in Swagger UI's list.
type DocsLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// api answers the api route with Swagger UI.
func (d *Docs) api(doc *Documentation) web.Handler {
	return func(r *web.Request) *web.Response {
		page := Page{
			Documentation:                     doc.Name,
			DocumentationTitle:                cmpOr(doc.Title, doc.Name),
			Assets:                            map[string]string{},
			OperationsSorter:                  nullable(doc.OperationsSort),
			ValidatorURL:                      nullable(doc.ValidatorURL),
			DarkMode:                          doc.UI.Display.DarkMode,
			DocExpansion:                      cmpOr(doc.UI.Display.DocExpansion, "none"),
			Filter:                            doc.UI.Display.Filter,
			PersistAuthorization:              doc.UI.Authorization.PersistAuthorization,
			UsePKCEWithAuthorizationCodeGrant: doc.UI.Authorization.OAuth2.UsePKCEWithAuthorizationCodeGrant,
			Config:                            doc,
		}
		if configURL := doc.AdditionalConfigURL; configURL != "" {
			if strings.HasPrefix(configURL, "https://") || strings.HasPrefix(configURL, "http://") {
				page.ConfigURL = configURL
			} else {
				slog.WarnContext(r, "L5-Swagger: additional_config_url has an invalid scheme and was ignored", "url", configURL)
			}
		}
		for _, scheme := range doc.SecurityDefinitions.SecuritySchemes {
			if scheme != nil && scheme.Type == "oauth2" {
				page.OAuth2 = true
			}
		}

		for _, name := range []string{"swagger-ui.css", "favicon-32x32.png", "favicon-16x16.png", "swagger-ui-bundle.js", "swagger-ui-standalone-preset.js"} {
			link, err := d.assetURL(r, doc, name)
			if err != nil {
				return web.Fail(err)
			}
			page.Assets[name] = link
		}
		for _, other := range d.config.Documentations {
			if other.Routes.Docs == "" {
				continue
			}
			link, err := docsURL(r, other)
			if err != nil {
				return web.Fail(err)
			}
			page.URLsToDocs = append(page.URLsToDocs, DocsLink{Name: cmpOr(other.Title, other.Name), URL: link})
		}
		if doc.Routes.OAuth2Callback != "" {
			link, err := routeURL(r, doc, "oauth2_callback")
			if err != nil {
				return web.Fail(err)
			}
			page.OAuth2RedirectURL = link
		}

		return web.View("l5-swagger::index", page)
	}
}

// nullable is nil for an empty setting, so the page writes null.
func nullable(value string) any {
	if value == "" {
		return nil
	}

	return value
}
