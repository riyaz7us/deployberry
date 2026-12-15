package containerapps

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

// An install's answer carries the app it created, on success and on failure after the record exists.
func TestInstalledApp(t *testing.T) {
	app := &repository.Application{Path: "/var/www/blog.example.com", Domain: "blog.example.com", Status: StatusFailed}
	app.ID = 12
	containerApp := &repository.ContainerApp{HostPort: 9001, ProjectName: "wordpress-a1b2c3"}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	errs.Respond(c, http.StatusInternalServerError, errors.New("Failed to start containers"),
		gin.H{"steps": []any{}}, installedApp(app, containerApp))

	var body struct {
		Success bool           `json:"success"`
		App     map[string]any `json:"app"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"id": 12.0, "path": "/var/www/blog.example.com", "domain": "blog.example.com",
		"host_port": 9001.0, "project_name": "wordpress-a1b2c3", "status": "failed",
	}
	if body.Success || !reflect.DeepEqual(body.App, want) {
		t.Errorf("body = %s, want app %v", w.Body, want)
	}
}
