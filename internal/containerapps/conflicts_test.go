package containerapps

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// An install that would take another app's domain or folder is refused before anything is created.
func TestInstallConflicts(t *testing.T) {
	openTestDB(t)
	app, _ := testApp(t, "blog.example.com", "")
	parent := app.Path[:strings.LastIndexAny(app.Path, `/\`)]
	folder := app.Path[len(parent)+1:]
	repository.GetDB().Create(&repository.WebConfig{Domain: "site.example.com", RootPath: "/var/www/html"})

	for _, tt := range []struct{ body, want string }{
		{`{"path":"/srv","appName":"shop","domain":"Blog.Example.com","image":"nginx"}`, "blog.example.com is already used by the app blog"},
		{`{"path":"/srv","appName":"shop","domain":"site.example.com","image":"nginx"}`, "site.example.com is already used by a web site"},
		{`{"path":"` + strings.ReplaceAll(parent, `\`, `\\`) + `","appName":"` + folder + `","image":"nginx"}`, "Another app already uses " + app.Path},
	} {
		w := serve(http.MethodPost, "/install/:slug", "/install/custom", tt.body, installHandler)
		var body struct{ Error string }
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != http.StatusConflict || body.Error != tt.want {
			t.Errorf("%s: status %d, body %s; want 409 %q", tt.body, w.Code, w.Body, tt.want)
		}
	}
}

func TestDomainOwner(t *testing.T) {
	openTestDB(t)
	app, _ := testApp(t, "blog.example.com", "")
	repository.GetDB().Create(&repository.WebConfig{Domain: "kept.example.com", RootPath: "/var/www/kept.example.com"})

	for _, tt := range []struct {
		domain  string
		except  uint
		appPath string
		want    string
	}{
		{"blog.example.com", 0, "/x", "the app blog"},
		{"blog.example.com", app.ID, "/x", ""}, // its own domain
		{"kept.example.com", 0, "/var/www/other", "a web site"},
		{"kept.example.com", 0, "/var/www/kept.example.com", ""}, // left by an app deleted with its data kept
		{"free.example.com", 0, "/x", ""},
		{"", 0, "/x", ""},
	} {
		if got, err := domainOwner(tt.domain, tt.except, tt.appPath); err != nil || got != tt.want {
			t.Errorf("domainOwner(%q, %d, %q) = %q, %v; want %q", tt.domain, tt.except, tt.appPath, got, err, tt.want)
		}
	}
}
