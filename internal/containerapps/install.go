package containerapps

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"

	"github.com/gin-gonic/gin"
)

var (
	domainRegex  = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$`)
	appNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]+( [a-zA-Z0-9_-]+)*$`)
)

type InstallRequest struct {
	Path             string            `json:"path" binding:"required"`
	Domain           string            `json:"domain"` // Optional for direct TCP/IP / database services
	AppName          string            `json:"appName" binding:"required"`
	Vars             map[string]string `json:"vars"`             // User input variables
	DeploymentMethod string            `json:"deploymentMethod"` // git, none, image, compose
	GitRepo          string            `json:"gitRepo"`
	GitBranch        string            `json:"gitBranch"`
	Image            string            `json:"image"`
	ComposeTemplate  string            `json:"compose_template"`
	ContainerPort    int               `json:"container_port"`
	EnvContent       string            `json:"env_content"`
	Profiles         string            `json:"profiles"`
	Volumes          []string          `json:"volumes"` // Folders inside a single-container app whose data is kept
}

// buildCustomManifest creates a manifest for user-defined containers (Git, Dockerfile, Image, Compose).
// Each of volumePaths gets a named volume, except in a compose file of the user's own.
func buildCustomManifest(req InstallRequest, volumePaths []string) *manifest.Manifest {
	port := req.ContainerPort
	if port <= 0 {
		port = 80
	}

	source := "build: ."
	switch {
	case req.ComposeTemplate != "":
		return &manifest.Manifest{
			Name:            "custom-container",
			DisplayName:     req.AppName,
			Version:         "1.0",
			ComposeTemplate: req.ComposeTemplate,
		}
	case req.Image != "":
		source = fmt.Sprintf("image: %s", req.Image)
	}

	serviceVolumes, topLevelVolumes := volumeYAML(volumePaths)
	compose := fmt.Sprintf(`services:
  app:
    %s
    restart: unless-stopped
    env_file:
      - .env
    ports:
      - "{HOST_PORT}:%d"
    extra_hosts:
      - "host.docker.internal:host-gateway"
      - "host.containers.internal:host-gateway"
%s%s`, source, port, serviceVolumes, topLevelVolumes)

	return &manifest.Manifest{
		Name:            "custom-container",
		DisplayName:     req.AppName,
		Version:         "1.0",
		ComposeTemplate: compose,
	}
}

// resolveHostPort determines the host port to bind: explicit user port > direct service port > compose port > free port
func resolveHostPort(req InstallRequest, composeDetectedPort int) (int, error) {
	// 1. Explicit APP_PORT override in user variables
	if portVal, ok := req.Vars["APP_PORT"]; ok && portVal != "" {
		if p, err := strconv.Atoi(portVal); err == nil && IsPortAvailable(p) {
			return p, nil
		}
	}

	// 2. Direct TCP / database service without domain requesting specific container port (e.g. 5432)
	if req.Domain == "" && req.ContainerPort > 0 && IsPortAvailable(req.ContainerPort) {
		return req.ContainerPort, nil
	}

	// 3. Compose template containing an explicitly published host port
	if composeDetectedPort > 0 && IsPortAvailable(composeDetectedPort) {
		return composeDetectedPort, nil
	}

	// 4. Default: dynamically allocate a free port from 9000-10000
	return GetFreePort()
}

// setAppOwnership ensures panel_apps:www-data owns all deployed container directory files
func setAppOwnership(appPath string) {
	shell.ExecuteCommand(fmt.Sprintf("chown -R panel_apps:www-data %s", shell.EscapeShellArg(appPath)))
}

// stripInlineComment removes an unquoted trailing "# comment" from an env line
func stripInlineComment(line string) string {
	var inSingle, inDouble bool
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble && i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') {
				return strings.TrimSpace(line[:i])
			}
		}
	}
	return line
}

// parseEnvContent extracts KEY=VAL pairs from raw .env text
func parseEnvContent(content string, target map[string]string) {
	if content == "" {
		return
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = stripInlineComment(line)
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			if key != "" {
				target[key] = val
			}
		}
	}
}

func endInstall(app *repository.Application, status string) {
	_ = storeStatus(app, status)
	statusChanges.Notify()
}

// installedApp is the "app" field of an install's answer, so that an orchestrator can find the app
// it created without searching for it. Installs that fail after the app record exists send it too.
func installedApp(app *repository.Application, containerApp *repository.ContainerApp) gin.H {
	return gin.H{"app": gin.H{
		"id":           app.ID,
		"path":         app.Path,
		"domain":       app.Domain,
		"host_port":    containerApp.HostPort,
		"project_name": containerApp.ProjectName,
		"status":       app.Status,
	}}
}

// installHandler handles deploying container applications
func installHandler(c *gin.Context) {
	slug := c.Param("slug")

	var req InstallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if req.Domain != "" && !domainRegex.MatchString(req.Domain) {
		errs.Fail(c, http.StatusBadRequest, "Invalid domain name format")
		return
	}

	if !appNameRegex.MatchString(req.AppName) {
		errs.Fail(c, http.StatusBadRequest, "Invalid application name format")
		return
	}

	req.Image = strings.TrimSpace(req.Image)
	if req.Image != "" && !imageRegex.MatchString(req.Image) {
		errs.Fail(c, http.StatusBadRequest, "Invalid Docker image name")
		return
	}
	volumePaths, err := cleanVolumePaths(req.Volumes)
	if err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	appPath := filepath.Join(req.Path, req.AppName)
	if req.Domain != "" {
		appPath = filepath.Join(req.Path, req.Domain)
	}
	release, ok := reserveInstall(c, appPath, req.Domain)
	if !ok {
		return
	}
	defer release()

	// 1. Verify Docker runtime
	if err := docker.Install(); err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Docker setup failed: %w", err))
		return
	}

	// 2. Load or Build Manifest
	var m *manifest.Manifest
	if slug == "custom" {
		if req.Image != "" && req.ComposeTemplate == "" {
			declared, err := imageVolumePaths(req.Image)
			if err != nil {
				errs.Respond(c, http.StatusBadRequest, err)
				return
			}
			volumePaths = append(declared, volumePaths...)
		}
		m = buildCustomManifest(req, volumePaths)
	} else {
		m, err = FetchManifest(slug)
		if err != nil {
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to load manifest: %w", err))
			return
		}
	}

	// 3. Inspect Compose Template (Single AST parse for primary service, port, and profiles)
	inspection := InspectCompose(m.ComposeTemplate)

	// 4. Prepare App Directory
	if err := os.MkdirAll(appPath, 0755); err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to create app directory"))
		return
	}
	setAppOwnership(appPath)

	kept, err := keptSettings(appPath)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}

	// 5. Resolve Host Port
	hostPort, err := resolveHostPort(req, inspection.DetectedPort)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Port allocation failed: %w", err))
		return
	}

	// 6. Collect the user's variables
	userVars := installVars(m, req)
	generateSecrets(m, userVars, kept)
	varsJSON, _ := json.Marshal(userVars)

	// 7. Register Application Records in Database
	db := repository.GetDB()
	app := &repository.Application{
		Path:         appPath,
		Domain:       req.Domain,
		Provider:     slug,
		Title:        req.AppName,
		DisplayName:  m.DisplayName,
		Version:      m.Version,
		Database:     "",
		DeployMethod: req.DeploymentMethod,
		Status:       StatusInstalling,
		Language:     "docker",
		Variables:    string(varsJSON),
	}

	if err := db.Create(app).Error; err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to save app record"))
		return
	}

	containerApp := &repository.ContainerApp{
		ApplicationID: app.ID,
		HostPort:      hostPort,
		ContainerName: inspection.PrimaryService,
		ProjectName:   projectNameFor(req.AppName, kept),
		GitRepo:       strings.TrimSpace(req.GitRepo),
		GitBranch:     strings.TrimSpace(req.GitBranch),
		SettingsSaved: true,
		Template:      templateYAML(m),
	}
	vars := composeVars(app, containerApp, userVars)
	containerApp.ComposeFile = shell.SubstituteVars(m.ComposeTemplate, vars)
	statusChanges.Notify() // a new app
	if err := db.Create(containerApp).Error; err != nil {
		endInstall(app, StatusFailed)
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to save container metadata"), installedApp(app, containerApp))
		return
	}

	// 8. Execute Install Lifecycle Steps
	steps, err := RunLifecycle(m, m.ComposeTemplate, vars, inspection.PrimaryService, false)
	if err != nil {
		endInstall(app, StatusFailed)
		errs.Respond(c, http.StatusInternalServerError, err, gin.H{"steps": steps}, installedApp(app, containerApp))
		return
	}

	if err := RefreshStatus(app); err != nil {
		errs.Log("[status] "+app.Title+":", err)
		endInstall(app, StatusUnknown) // the watcher replaces it once docker can be reached
	}
	response := installedApp(app, containerApp)
	response["success"], response["message"], response["steps"] = true, "Installed successfully", steps

	// 9. Point the domain at the app. The app itself runs either way, so a problem here is a warning;
	// the domain can be published again from the app's page.
	if err := ConfigureAppWebserver(app); err != nil {
		response["warning"] = err.Error()
	}
	c.JSON(http.StatusOK, response)
}
