package containerapps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ApplicationStatus represents the current status of an application
type ApplicationStatus struct {
	Status      string `json:"status"`
	IsRunning   bool   `json:"is_running"`
	IsHealthy   bool   `json:"is_healthy"`
	LastChecked string `json:"last_checked"`
	StartedAt   string `json:"started_at,omitempty"` // of the app's main container, while it runs
	Error       string `json:"error,omitempty"`      // why the status is unknown

	Containers []ContainerStatus `json:"containers,omitempty"`
}

// ApplicationConfig represents configuration for an application
type ApplicationConfig struct {
	Variables map[string]string `json:"variables"`
}

const nativeAppError = "This is a native application. Native apps are managed by the legacy/native release of DeployBerry."

// LoadApp finds the application named by the request's :id parameter, or answers with an error.
func LoadApp(c *gin.Context) (*repository.Application, bool) {
	app, err := repository.FindApp(c.Param("id"))
	if err != nil {
		failLookup(c, err)
		return nil, false
	}
	return app, true
}

// failLookup answers a request whose app could not be loaded: 404 when it does not exist.
func failLookup(c *gin.Context, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		errs.Fail(c, http.StatusNotFound, "Application not found")
		return
	}
	errs.Respond(c, http.StatusInternalServerError, err)
}

// loadApp is LoadApp. With managedOnly, it refuses apps that neither Docker nor OtherApps manage:
// without OtherApps, records left from a native installation are only listed.
func loadApp(c *gin.Context, managedOnly bool) (*repository.Application, bool) {
	app, ok := LoadApp(c)
	if ok && managedOnly && !app.InDocker() && OtherApps == nil {
		errs.Fail(c, http.StatusBadRequest, nativeAppError)
		return nil, false
	}
	return app, ok
}

// listApplications returns all installed applications
func listApplications(c *gin.Context) {
	var applications []repository.Application
	query := repository.GetDB().Model(&repository.Application{})

	if search := c.Query("search"); search != "" {
		like := "%" + search + "%"
		query = query.Where("title LIKE ? OR display_name LIKE ? OR domain LIKE ? OR path LIKE ?", like, like, like, like)
	}
	if status := c.Query("status"); status != "" {
		query = query.Where("status = ?", status)
	}
	if provider := c.Query("provider"); provider != "" {
		query = query.Where("provider = ?", provider)
	}

	if err := query.Order("created_at DESC").Find(&applications).Error; err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to fetch applications"))
		return
	}

	type AppResponse struct {
		ID           uint      `json:"id"`
		Path         string    `json:"path"`
		Domain       string    `json:"domain"`
		Provider     string    `json:"provider"`
		Title        string    `json:"title"`
		DisplayName  string    `json:"display_name"`
		Version      string    `json:"version"`
		Runtime      string    `json:"runtime"`
		DeployMethod string    `json:"deploy_method"`
		Status       string    `json:"status"`
		Variables    string    `json:"variables"`
		CreatedAt    time.Time `json:"created_at"`
		UpdatedAt    time.Time `json:"updated_at"`
	}

	responseData := make([]AppResponse, len(applications))
	for i, app := range applications {
		responseData[i] = AppResponse{
			ID:           app.ID,
			Path:         app.Path,
			Domain:       app.Domain,
			Provider:     app.Provider,
			Title:        app.Title,
			DisplayName:  app.DisplayName,
			Version:      app.Version,
			Runtime:      app.Language,
			DeployMethod: app.DeployMethod,
			Status:       app.Status,
			Variables:    app.Variables,
			CreatedAt:    app.CreatedAt,
			UpdatedAt:    app.UpdatedAt,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    responseData,
		"count":   len(responseData),
	})
}

// getApplication returns a specific application by ID
func getApplication(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}

	description := "Containerized application managed by Docker Compose"
	webserver := "proxy"
	processManager := "docker-compose"
	commands := make(map[string]interface{})

	if !app.InDocker() {
		if OtherApps != nil {
			info := OtherApps.Describe(app)
			description, webserver, processManager = info.Description, info.Webserver, info.ProcessManager
			if info.Commands != nil {
				commands = info.Commands
			}
		} else {
			description = nativeAppError
			webserver, processManager = "unknown", "unknown"
		}
	} else if app.Provider != "custom" {
		if m, err := FetchManifest(app.Provider); err == nil {
			description = m.Description
			webserver = m.Webserver.Mode
			for key, cmd := range m.Commands {
				commands[key] = map[string]interface{}{
					"label": cmd.Label,
					"run":   cmd.Run,
					"args":  cmd.Args,
				}
			}
		}
	}

	response := gin.H{
		"success": true,
		"data": gin.H{
			"id":              app.ID,
			"name":            app.Title,
			"title":           app.Title,
			"display_name":    app.DisplayName,
			"description":     description,
			"version":         app.Version,
			"provider":        app.Provider,
			"path":            app.Path,
			"domain":          app.Domain,
			"status":          app.Status,
			"runtime":         app.Language,
			"webserver":       webserver,
			"process_manager": processManager,
			"deploy_method":   app.DeployMethod,
			"variables":       app.Variables,
			"created_at":      app.CreatedAt,
			"updated_at":      app.UpdatedAt,
		},
	}
	if len(commands) > 0 {
		response["commands"] = commands
	}
	c.JSON(http.StatusOK, response)
}

// getApplicationStatus returns the current status of an application. For container apps it asks
// docker, also for the state of each container; other apps have their recorded status.
func getApplicationStatus(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}
	result := ApplicationStatus{Status: app.Status, LastChecked: time.Now().Format(time.RFC3339)}
	if app.InDocker() {
		ctx, cancel := context.WithTimeout(c.Request.Context(), dockerTimeout)
		defer cancel()
		status, containers, err := liveStatus(ctx, app)
		if err != nil {
			status, result.Error = StatusUnknown, err.Error()
		}
		if !installStatus(app.Status) {
			result.Status = status
		}
		mainService := containerAppOf(app).ContainerName
		for _, container := range containers {
			cs := containerStatus(container)
			result.Containers = append(result.Containers, cs)
			if cs.State == "running" {
				result.IsRunning = true
				if cs.Service == mainService {
					result.StartedAt = cs.StartedAt.Format(time.RFC3339)
				}
			}
		}
	} else {
		result.IsRunning = app.Status == StatusRunning
	}
	result.IsHealthy = result.Status == StatusRunning
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// getApplicationConfig returns the stored variables of an application
func getApplicationConfig(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}
	variables := make(map[string]string)
	if app.Variables != "" {
		_ = json.Unmarshal([]byte(app.Variables), &variables)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    ApplicationConfig{Variables: variables},
	})
}

// updateApplication updates an application's stored variables
func updateApplication(c *gin.Context) {
	var req struct {
		Path      string            `json:"path" binding:"required"`
		Variables map[string]string `json:"variables"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	app, err := repository.FindAppByPath(req.Path)
	if err != nil {
		failLookup(c, err)
		return
	}

	if req.Variables != nil {
		variablesJSON, _ := json.Marshal(req.Variables)
		app.Variables = string(variablesJSON)
	}
	app.UpdatedAt = time.Now()
	if err := repository.GetDB().Model(app).Select("variables", "updated_at").Updates(app).Error; err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to update application"))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Application updated successfully",
		"data":    app,
	})
}

// executeApplicationCommand runs a lifecycle action (start, stop, restart) on the compose stack
func executeApplicationCommand(commandName string) gin.HandlerFunc {
	statusAfter := map[string]string{
		"start":   StatusRunning,
		"stop":    StatusStopped,
		"restart": StatusRunning,
	}
	return func(c *gin.Context) {
		app, ok := loadApp(c, true)
		if !ok {
			return
		}

		unlock, ok := lockForRequest(c, app.ID, commandName)
		if !ok {
			return
		}
		defer unlock()

		var output string
		var err error
		if app.InDocker() {
			output, err = RunContainerLifecycleCommand(app, commandName)
		} else {
			output, err = OtherApps.Run(app, commandName, nil)
		}
		if app.InDocker() {
			refreshAfterAction(app) // also after a failure, which may have stopped a part of the app
		}
		if err != nil {
			err = fmt.Errorf("Failed to execute lifecycle command '%s': %w", commandName, err)
			errs.Respond(c, http.StatusInternalServerError, err, gin.H{"output": output})
			return
		}

		if !app.InDocker() {
			_ = storeStatus(app, statusAfter[commandName])
			statusChanges.Notify()
		}

		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": fmt.Sprintf("Command '%s' executed successfully", commandName),
			"status":  app.Status,
			"output":  output,
		})
	}
}

// refreshAfterAction stores what an action did to the app. If that fails, the watcher does it
// as soon as docker can be reached again.
func refreshAfterAction(app *repository.Application) {
	if err := RefreshStatus(app); err != nil {
		errs.Log("[status] "+app.Title+":", err)
	}
}

// deleteApplication removes the compose stack and, unless keep_data is set, its files, volumes and web config
func deleteApplication(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}

	unlock, ok := lockForRequest(c, app.ID, "delete")
	if !ok {
		return
	}
	defer unlock()

	keepData := c.Query("keep_data") == "true"
	if !app.InDocker() && OtherApps != nil {
		message, err := OtherApps.Delete(app, keepData)
		if err != nil {
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to delete application: %w", err))
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": message})
		return
	}
	if !app.InDocker() {
		// Only the record: removing a native app's runtime, database and files needs the legacy release.
		if err := repository.GetDB().Delete(app).Error; err != nil {
			errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to remove application record"))
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Application record removed. Its files, database and processes were left on the server.",
		})
		return
	}

	if err := deleteContainerApp(app, keepData); err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to delete container app: %w", err))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Application deleted successfully",
	})
}

// updateApplicationManifest pulls the latest template and runs its update steps
func updateApplicationManifest(c *gin.Context) {
	app, ok := loadApp(c, true)
	if !ok {
		return
	}

	unlock, ok := lockForRequest(c, app.ID, "update")
	if !ok {
		return
	}
	defer unlock()

	response := gin.H{"success": true, "message": "Application updated successfully"}
	if app.InDocker() {
		steps, err := updateContainerApp(app)
		refreshAfterAction(app)
		if err != nil {
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to update container app: %w", err))
			return
		}
		response["steps"] = steps
	} else {
		output, err := OtherApps.Update(app)
		if err != nil {
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to update application: %w", err))
			return
		}
		response["output"] = output
	}
	if err := ConfigureAppWebserver(app); err != nil {
		response["warning"] = err.Error()
	}
	// Only this column: the status may have changed during the update
	repository.GetDB().Model(app).UpdateColumn("updated_at", time.Now())
	response["status"] = app.Status

	c.JSON(http.StatusOK, response)
}

// runApplicationCommand executes a manifest command inside the application's container
func runApplicationCommand(c *gin.Context) {
	var req struct {
		Command string            `json:"command" binding:"required"`
		Args    map[string]string `json:"args,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	app, ok := loadApp(c, true)
	if !ok {
		return
	}

	var output string
	var err error
	if app.InDocker() {
		output, err = runContainerAppCommand(app, req.Command, req.Args)
	} else {
		output, err = OtherApps.Run(app, req.Command, req.Args)
	}
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to execute command: %w", err), gin.H{"output": output})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Command '%s' executed successfully", req.Command),
		"output":  output,
	})
}

// getApplicationLogs returns the compose stack's logs, or with ?service= those of one service
func getApplicationLogs(c *gin.Context) {
	app, ok := loadApp(c, true)
	if !ok {
		return
	}

	service := c.Query("service")
	var output string
	var err error
	if app.InDocker() {
		if !checkService(c, app, service, http.StatusBadRequest) {
			return
		}
		output, err = containerAppLogs(app, c.Query("lines"), service)
	} else if service != "" {
		errs.Fail(c, http.StatusBadRequest, "Only container apps have services")
		return
	} else {
		output, err = OtherApps.Logs(app, c.Query("lines"))
	}
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to fetch logs: %w", err), gin.H{"output": output})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"logs":    output,
	})
}

// listEditableFiles lists files of an application that can be edited in the UI.
// Container apps have none: their compose file and .env are rewritten on every update.
func listEditableFiles(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}
	files := []string{}
	if !app.InDocker() && OtherApps != nil {
		var err error
		if files, err = OtherApps.EditableFiles(app); err != nil {
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to list editable files: %w", err))
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"files":   files,
	})
}

// ConfigureAppWebserver points the application's domain at its container through Caddy
func ConfigureAppWebserver(app *repository.Application) error {
	if app.Domain == "" {
		return nil // Direct IP / domainless service, no web server config required
	}
	if !app.InDocker() {
		if OtherApps == nil {
			return fmt.Errorf("%s", nativeAppError)
		}
		cfg, err := OtherApps.WebConfig(app)
		if err != nil {
			return err
		}
		return webservers.CreateWebConfigs(cfg)
	}

	containerApp, err := repository.FindContainerApp(app.ID)
	if err != nil {
		return err
	}

	return webservers.CreateWebConfigs(webservers.WebConfig{
		Domain:          app.Domain,
		RootPath:        app.Path,
		EnableGzip:      true,
		EnableCache:     true,
		ReverseProxyURL: fmt.Sprintf("http://127.0.0.1:%d", containerApp.HostPort),
	})
}

// republishApplicationWebConfig regenerates and deploys the application's web server config
func republishApplicationWebConfig(c *gin.Context) {
	app, ok := loadApp(c, true)
	if !ok {
		return
	}
	if app.Domain == "" {
		errs.Fail(c, http.StatusBadRequest, "This application has no domain configured (Direct TCP/IP service)")
		return
	}

	err := ConfigureAppWebserver(app)
	if webservers.IsCaddyUnavailable(err) {
		errs.Respond(c, http.StatusConflict, err)
		return
	}
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to republish web server configuration: %w", err))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Web server configuration republished and reloaded successfully",
	})
}
