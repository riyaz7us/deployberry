package containerapps

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
)

type domainResponse struct {
	Success bool         `json:"success"`
	Error   string       `json:"error"`
	Domain  string       `json:"domain"`
	Warning string       `json:"warning"`
	Steps   []StepResult `json:"steps"`
}

// fakeSites records what is published and removed; publishing fails with err.
func fakeSites(t *testing.T, err error) (published, removed *[]string) {
	t.Helper()
	published, removed = &[]string{}, &[]string{}
	originalPublish, originalRemove := publishSite, removeSite
	publishSite = func(app *repository.Application) error {
		*published = append(*published, app.Domain)
		return err
	}
	removeSite = func(domain string) { *removed = append(*removed, domain) }
	t.Cleanup(func() { publishSite, removeSite = originalPublish, originalRemove })
	return published, removed
}

func putDomain(t *testing.T, id uint, domain string) (int, domainResponse) {
	t.Helper()
	w := serve(http.MethodPut, "/applications/:id/domain", fmt.Sprintf("/applications/%d/domain", id), `{"domain":"`+domain+`"}`, changeDomain)
	var res domainResponse
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("%s: %v", w.Body, err)
	}
	return w.Code, res
}

func appDomain(t *testing.T, id uint) string {
	app, err := repository.FindApp(id)
	if err != nil {
		t.Fatal(err)
	}
	return app.Domain
}

func TestChangeDomain(t *testing.T) {
	openTestDB(t)
	app, _ := testApp(t, "old.example.com", testTemplate)
	actions := fakeCompose(t, nil)
	published, removed := fakeSites(t, nil)

	code, res := putDomain(t, app.ID, "New.Example.com")
	if code != http.StatusOK || res.Domain != "new.example.com" || len(res.Steps) != 1 {
		t.Fatalf("%d %+v", code, res)
	}
	if appDomain(t, app.ID) != "new.example.com" || !reflect.DeepEqual(*published, []string{"new.example.com"}) ||
		!reflect.DeepEqual(*removed, []string{"old.example.com"}) || !reflect.DeepEqual(*actions, []string{"up -d"}) {
		t.Errorf("published %v, removed %v, compose %v", *published, *removed, *actions)
	}
	if env := readFile(t, filepath.Join(app.Path, ".env")); !strings.Contains(env, "DOMAIN=new.example.com\n") {
		t.Errorf(".env:\n%s", env)
	}

	// Without a domain, the app is reached on its port again
	if code, res := putDomain(t, app.ID, ""); code != http.StatusOK || res.Domain != "" {
		t.Fatalf("remove: %d %+v", code, res)
	}
	if compose := readFile(t, filepath.Join(app.Path, "docker-compose.yml")); !strings.Contains(compose, `- "9001:80"`) {
		t.Errorf("compose:\n%s", compose)
	}
	if !reflect.DeepEqual(*removed, []string{"old.example.com", "new.example.com"}) || len(*published) != 1 {
		t.Errorf("published %v, removed %v", *published, *removed)
	}

	// Unchanged: nothing to do
	if code, res := putDomain(t, app.ID, ""); code != http.StatusOK || len(*actions) != 2 || len(res.Steps) != 0 {
		t.Errorf("unchanged: %d %+v, compose %v", code, res, *actions)
	}
}

func TestChangeDomainRefusals(t *testing.T) {
	openTestDB(t)
	app, _ := testApp(t, "blog.example.com", testTemplate)
	testApp(t, "shop.example.com", testTemplate)
	old, _ := testApp(t, "old.example.com", "")
	fakeCompose(t, nil)
	fakeSites(t, nil)

	for _, tt := range []struct {
		id           uint
		domain, want string
		code         int
	}{
		{app.ID, "not a domain", "Invalid domain name format", http.StatusBadRequest},
		{app.ID, "shop.example.com", "shop.example.com is already used by the app blog", http.StatusConflict},
		{old.ID, "new.example.com", "Redeploy this app once before applying settings", http.StatusConflict},
	} {
		if code, res := putDomain(t, tt.id, tt.domain); code != tt.code || res.Error != tt.want {
			t.Errorf("%s: %d %q, want %d %q", tt.domain, code, res.Error, tt.code, tt.want)
		}
	}
}

// A failed change leaves the app with its old domain and site.
func TestChangeDomainRollback(t *testing.T) {
	openTestDB(t)
	app, _ := testApp(t, "old.example.com", testTemplate)

	fakeCompose(t, errors.New("port is already allocated"))
	published, removed := fakeSites(t, nil)
	code, res := putDomain(t, app.ID, "new.example.com")
	if code != http.StatusInternalServerError || len(res.Steps) != 1 || appDomain(t, app.ID) != "old.example.com" {
		t.Fatalf("apply failed: %d %+v, domain %s", code, res, appDomain(t, app.ID))
	}
	if !reflect.DeepEqual(*published, []string{"new.example.com"}) || !reflect.DeepEqual(*removed, []string{"new.example.com"}) {
		t.Errorf("published %v, removed %v: the old site must stay", *published, *removed)
	}

	fakeCompose(t, nil)
	published, removed = fakeSites(t, errors.New("Caddy rejected the configuration"))
	if code, _ := putDomain(t, app.ID, "new.example.com"); code != http.StatusInternalServerError || appDomain(t, app.ID) != "old.example.com" {
		t.Errorf("publish failed: %d, domain %s", code, appDomain(t, app.ID))
	}

	// Without a running Caddy the domain is still changed, with a warning
	fakeSites(t, webservers.ErrCaddyNotRunning)
	if code, res := putDomain(t, app.ID, "new.example.com"); code != http.StatusOK || res.Warning == "" || appDomain(t, app.ID) != "new.example.com" {
		t.Errorf("Caddy stopped: %d %+v", code, res)
	}
}
