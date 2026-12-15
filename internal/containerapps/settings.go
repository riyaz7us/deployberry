package containerapps

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// An app's .env and compose file are rewritten on every update, so everything in them has to be
// reproducible from the database: the user's variables are stored in Application.Variables, and
// the variables below are derived from the Application and ContainerApp records.

const projectNameVar = "COMPOSE_PROJECT_NAME"

// systemVarKeys are set by the panel and cannot be overridden by users.
var systemVarKeys = []string{
	"APP_PATH", "APP_NAME", "DOMAIN", "HOST_PORT", "APP_PORT",
	"DEPLOYMENT_METHOD", "GIT_REPO", "GIT_BRANCH", projectNameVar,
}

var invalidProjectChars = regexp.MustCompile(`[^a-z0-9_-]+`)

// composeVars returns the complete variables of an app: the user's plus the panel's own.
func composeVars(app *repository.Application, containerApp *repository.ContainerApp, userVars map[string]string) map[string]string {
	vars := withoutSystemVars(userVars)
	vars["APP_PATH"] = app.Path
	vars["APP_NAME"] = app.Title
	vars["DOMAIN"] = app.Domain
	vars["HOST_PORT"] = strconv.Itoa(containerApp.HostPort)
	vars["APP_PORT"] = strconv.Itoa(containerApp.HostPort)
	vars["DEPLOYMENT_METHOD"] = app.DeployMethod
	vars["GIT_REPO"] = containerApp.GitRepo
	vars["GIT_BRANCH"] = containerApp.GitBranch
	// Without a project name, compose derives it from the folder, as for apps installed before
	// the panel chose the name. Setting one for them would detach them from their volumes.
	if containerApp.ProjectName != "" {
		vars[projectNameVar] = containerApp.ProjectName
	}
	return vars
}

// withoutSystemVars returns a copy of vars without the keys that the panel sets itself.
func withoutSystemVars(vars map[string]string) map[string]string {
	result := make(map[string]string, len(vars))
	for k, v := range vars {
		result[k] = v
	}
	for _, k := range systemVarKeys {
		delete(result, k)
	}
	return result
}

// installVars merges the template's defaults, the pasted .env content and the form's variables.
func installVars(m *manifest.Manifest, req InstallRequest) map[string]string {
	vars := make(map[string]string)
	parseEnvContent(req.EnvContent, vars)
	for k, v := range req.Vars {
		vars[k] = v
	}
	if profiles := strings.TrimSpace(req.Profiles); profiles != "" {
		vars["COMPOSE_PROFILES"] = profiles
	}
	applyDefaults(m, vars)
	return withoutSystemVars(vars)
}

// applyDefaults sets the template's variables that have no value yet to their defaults.
func applyDefaults(m *manifest.Manifest, vars map[string]string) {
	for _, v := range m.Variables {
		if _, set := vars[v.Key]; !set && v.Default != "" {
			vars[v.Key] = v.Default
		}
	}
}

// generateSecrets fills the template's generated variables that were left empty. Values in kept
// win over new ones: a database that already exists keeps the password it was created with.
func generateSecrets(m *manifest.Manifest, vars, kept map[string]string) {
	for _, v := range m.Variables {
		if !v.Generate || vars[v.Key] != "" {
			continue
		}
		if kept[v.Key] != "" {
			vars[v.Key] = kept[v.Key]
		} else {
			vars[v.Key] = rand.Text() // letters and digits only, safe in YAML, .env files and URLs
		}
	}
}

// newProjectName returns a unique compose project name. Compose prefixes volumes with it, so two
// apps must never share one, even when their folders have the same name.
func newProjectName(appName string) string {
	slug := strings.Trim(invalidProjectChars.ReplaceAllString(strings.ToLower(appName), "-"), "-_")
	if slug == "" {
		slug = "app"
	}
	return slug + "-" + strings.ToLower(rand.Text()[:6])
}

// keptSettings returns the .env of an app that was deleted from this folder with its data kept,
// or nil. Installing there again has to use the same project name to find the app's volumes.
func keptSettings(appPath string) (map[string]string, error) {
	env, err := readEnvFile(appPath)
	if err != nil || env["APP_PATH"] != appPath {
		return nil, err
	}
	return env, nil
}

// projectNameFor reuses the project name of kept data, or returns a new one.
func projectNameFor(appName string, kept map[string]string) string {
	if kept == nil {
		return newProjectName(appName)
	}
	return kept[projectNameVar] // empty for data from before project names: compose uses the folder
}

// storedVars returns the user's variables of an installed app. Apps installed before the panel
// stored all settings have the missing ones only in their .env file, so they are read from there;
// this also fills in the Git and project name fields of containerApp, without saving it.
func storedVars(app *repository.Application, containerApp *repository.ContainerApp) (map[string]string, error) {
	vars := make(map[string]string)
	if !containerApp.SettingsSaved {
		env, err := readEnvFile(app.Path)
		if err != nil {
			return nil, err
		}
		for k, v := range env {
			vars[k] = v
		}
		containerApp.GitRepo = env["GIT_REPO"]
		containerApp.GitBranch = env["GIT_BRANCH"]
		containerApp.ProjectName = env[projectNameVar]
	}
	if app.Variables != "" {
		var saved map[string]string
		if err := json.Unmarshal([]byte(app.Variables), &saved); err != nil {
			return nil, errs.Wrap(err, "Failed to read the app's variables")
		}
		for k, v := range saved {
			vars[k] = v
		}
	}
	return withoutSystemVars(vars), nil
}

// readEnvFile reads an .env file written by writeEnvFile. A missing file is empty.
func readEnvFile(appPath string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(appPath, ".env"))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, errs.Wrap(err, "Failed to read the .env file")
	}
	vars := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r"), "=")
		if !ok || strings.HasPrefix(strings.TrimSpace(key), "#") {
			continue
		}
		if unquoted, err := strconv.Unquote(value); err == nil && strings.HasPrefix(value, `"`) {
			value = unquoted
		}
		vars[strings.TrimSpace(key)] = value
	}
	return vars, nil
}
