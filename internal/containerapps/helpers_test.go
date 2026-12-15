package containerapps

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

// openTestDB opens a fresh panel database for the test.
func openTestDB(t *testing.T) {
	t.Helper()
	dataDir, dbPath := globals.DATA_DIR, globals.DB_PATH
	globals.DATA_DIR = t.TempDir()
	globals.DB_PATH = filepath.Join(globals.DATA_DIR, "panel.db")
	t.Cleanup(func() {
		_ = repository.Close()
		globals.DATA_DIR, globals.DB_PATH = dataDir, dbPath
	})
	if err := repository.InitDatabase(); err != nil {
		t.Fatal(err)
	}
}

const testTemplate = `name: blog
compose_template: |
  services:
    app:
      image: nginx
      env_file:
        - .env
      ports:
        - "{HOST_PORT}:80"
variables:
  - key: DB_PASSWORD
    prompt: Database password
    secret: true
    generate: true
  - key: WP_DEBUG
    default: "false"
update:
  - name: migrate
    run: echo migrating; exit 3
    run_on_host: true
`

// testApp creates a container app with a stored template (none when template is empty), with the
// host port 9001 and its files in a temporary folder.
func testApp(t *testing.T, domain, template string) (*repository.Application, *repository.ContainerApp) {
	t.Helper()
	app := &repository.Application{
		Path: t.TempDir(), Domain: domain, Provider: "custom", Title: "blog", Language: "docker",
		Status: StatusRunning, Variables: `{"DB_PASSWORD":"secret1","WP_DEBUG":"false"}`,
	}
	if err := repository.GetDB().Create(app).Error; err != nil {
		t.Fatal(err)
	}
	containerApp := &repository.ContainerApp{
		ApplicationID: app.ID, HostPort: 9001, ContainerName: "app", ProjectName: "blog-abc123",
		SettingsSaved: true, Template: template,
	}
	if err := repository.GetDB().Create(containerApp).Error; err != nil {
		t.Fatal(err)
	}
	return app, containerApp
}

// fakeCompose replaces docker compose: it records the actions and fails with err.
func fakeCompose(t *testing.T, err error) *[]string {
	t.Helper()
	var actions []string
	original, delay := runCompose, composeStartupDelay
	runCompose = func(appPath, action string) (string, error) {
		actions = append(actions, action)
		return "compose output", err
	}
	composeStartupDelay = 0
	t.Cleanup(func() { runCompose, composeStartupDelay = original, delay })
	return &actions
}

// serve sends one request to handler, routed as pattern.
func serve(method, pattern, path, body string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Handle(method, pattern, handler)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

