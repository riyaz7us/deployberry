package containerapps

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"

	"github.com/gin-gonic/gin"
)

var envKeyRegex = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// errNoTemplate means the app was installed before templates were stored with apps.
var errNoTemplate = errors.New("Redeploy this app once before applying settings")

// ConfigField is a variable of the app's template, with every field present.
type ConfigField struct {
	Key      string   `json:"key"`
	Prompt   string   `json:"prompt"`
	Default  string   `json:"default"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Generate bool     `json:"generate"`
	Type     string   `json:"type"`
	Options  []string `json:"options"`
	Helper   string   `json:"helper"`
}

// ApplicationConfig is the answer of GET and PATCH /applications/:id/config.
type ApplicationConfig struct {
	Variables map[string]string `json:"variables"` // what the next apply writes, without the panel's own keys
	Fields    []ConfigField     `json:"fields"`    // the template's variables; none for custom apps
	Applied   bool              `json:"applied"`   // false when the running .env differs from the variables
}

// loadContainerApp is loadApp for routes that only container apps have.
func loadContainerApp(c *gin.Context) (*repository.Application, *repository.ContainerApp, bool) {
	app, ok := loadApp(c, false)
	if !ok {
		return nil, nil, false
	}
	if !app.InDocker() {
		errs.Fail(c, http.StatusBadRequest, "Only container apps have settings")
		return nil, nil, false
	}
	containerApp, err := repository.FindContainerApp(app.ID)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to load the app's container settings"))
		return nil, nil, false
	}
	return app, containerApp, true
}

// appFields returns the variables of the app's template: the stored one, or for apps installed before
// templates were stored, the registry's current one. Custom apps have none.
func appFields(app *repository.Application, containerApp *repository.ContainerApp) []manifest.Variable {
	m := storedTemplate(containerApp)
	if m == nil && app.Provider != "custom" {
		m, _ = FetchManifest(app.Provider)
	}
	if m == nil {
		return nil
	}
	return m.Variables
}

// configOf describes the app's settings.
func configOf(app *repository.Application, containerApp *repository.ContainerApp) (ApplicationConfig, error) {
	userVars, err := storedVars(app, containerApp)
	if err != nil {
		return ApplicationConfig{}, err
	}
	config := ApplicationConfig{Variables: userVars, Fields: []ConfigField{}}
	for _, v := range appFields(app, containerApp) {
		options := v.Options
		if options == nil {
			options = []string{}
		}
		config.Fields = append(config.Fields, ConfigField{
			Key: v.Key, Prompt: v.Prompt, Default: v.Default, Required: v.Required, Secret: v.Secret,
			Generate: v.Generate, Type: v.Type, Options: options, Helper: v.Helper,
		})
	}
	running, err := os.ReadFile(filepath.Join(app.Path, ".env"))
	config.Applied = err == nil && string(running) == envFileContent(composeVars(app, containerApp, userVars))
	return config, nil
}

// getApplicationConfig returns the variables of a container app with its template's fields.
func getApplicationConfig(c *gin.Context) {
	app, containerApp, ok := loadContainerApp(c)
	if !ok {
		return
	}
	config, err := configOf(app, containerApp)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": config})
}

// patchApplicationConfig changes some of an app's variables and, with apply, applies them.
func patchApplicationConfig(c *gin.Context) {
	var req struct {
		Set   map[string]string `json:"set"`
		Unset []string          `json:"unset"`
		Apply bool              `json:"apply"`
		Force bool              `json:"force"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	app, containerApp, ok := loadContainerApp(c)
	if !ok {
		return
	}
	unlock, ok := lockForRequest(c, app.ID, "config")
	if !ok {
		return
	}
	defer unlock()
	if app.Status == StatusInstalling {
		errs.Fail(c, http.StatusConflict, "The app is being installed")
		return
	}

	vars, err := storedVars(app, containerApp)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	if message := checkChanges(req.Set, req.Unset, vars, appFields(app, containerApp), req.Force); message != "" {
		errs.Fail(c, http.StatusBadRequest, message)
		return
	}
	for _, key := range req.Unset {
		delete(vars, key)
	}
	for key, value := range req.Set {
		vars[key] = value
	}
	if err := saveVars(app, containerApp, vars); err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}

	response := gin.H{"success": true}
	if req.Apply {
		steps, err := applySettings(app, containerApp)
		refreshAfterAction(app)
		if errors.Is(err, errNoTemplate) {
			errs.Respond(c, http.StatusConflict, err)
			return
		}
		if err != nil {
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Saved, but applying failed: %w", err), gin.H{"steps": steps})
			return
		}
		response["steps"], response["status"] = steps, app.Status
	}
	config, err := configOf(app, containerApp)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	response["data"] = config
	c.JSON(http.StatusOK, response)
}

// checkChanges returns why the changes to an app's variables are refused, or "".
func checkChanges(set map[string]string, unset []string, vars map[string]string, fields []manifest.Variable, force bool) string {
	var system []string
	for _, key := range append(slices.Sorted(maps.Keys(set)), unset...) {
		if slices.Contains(systemVarKeys, key) && !slices.Contains(system, key) {
			system = append(system, key)
		}
	}
	if len(system) > 0 {
		return strings.Join(system, ", ") + " cannot be changed here"
	}
	for key, value := range set {
		if !envKeyRegex.MatchString(key) {
			return fmt.Sprintf("Invalid variable name %q", key)
		}
		if strings.ContainsAny(value, "\r\n") {
			return key + " cannot contain a line break"
		}
	}
	for _, f := range fields {
		if !f.Generate {
			continue
		}
		value, changed := set[f.Key]
		if slices.Contains(unset, f.Key) || (changed && value == "") {
			return f.Key + " is generated by the app template and cannot be removed"
		}
		if changed && value != vars[f.Key] && !force {
			return fmt.Sprintf("Changing %s does not change it inside the app's existing database. Send force: true to change it anyway.", f.Key)
		}
	}
	return ""
}

// saveVars stores the user's variables of an app. From then on the database has all of them.
func saveVars(app *repository.Application, containerApp *repository.ContainerApp, vars map[string]string) error {
	data, err := json.Marshal(withoutSystemVars(vars))
	if err != nil {
		return errs.Wrap(err, "Failed to encode the app's variables")
	}
	app.Variables = string(data)
	db := repository.GetDB()
	if err := db.Model(app).Update("variables", app.Variables).Error; err != nil {
		return errs.Wrap(err, "Failed to save the app's variables")
	}
	if !containerApp.SettingsSaved {
		containerApp.SettingsSaved = true
		if err := db.Save(containerApp).Error; err != nil {
			return errs.Wrap(err, "Failed to save the app's settings")
		}
	}
	return nil
}

// applySettings writes the app's .env and compose file again from its stored template and its current
// settings, and lets compose recreate what changed. It fetches no template or image and runs no
// update steps.
func applySettings(app *repository.Application, containerApp *repository.ContainerApp) ([]StepResult, error) {
	m := storedTemplate(containerApp)
	if m == nil {
		return nil, errNoTemplate
	}
	userVars, err := storedVars(app, containerApp)
	if err != nil {
		return nil, err
	}
	applyDefaults(m, userVars)
	vars := composeVars(app, containerApp, userVars)
	if err := writeComposeStack(app.Path, m.ComposeTemplate, vars); err != nil {
		return nil, err
	}
	containerApp.ComposeFile = shell.SubstituteVars(m.ComposeTemplate, vars)
	if err := repository.GetDB().Save(containerApp).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to save the compose file")
	}
	output, err := runCompose(app.Path, "up -d")
	step := StepResult{Index: 0, Name: "docker compose up -d", Output: output}
	if err != nil {
		step.Error = err.Error()
		return []StepResult{step}, fmt.Errorf("Failed to start the containers: %w", err)
	}
	return []StepResult{step}, nil
}
