package containerapps

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"

	"github.com/gin-gonic/gin"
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

// isContainerApp reports whether an application runs in Docker. Other apps are handled by
// OtherApps; without it, records left from a native installation are only listed.
func isContainerApp(app *repository.Application) bool {
	return app.Language == "docker"
}

// loadApp finds the application named by the :id parameter, or writes an error response.
// With managedOnly, apps that neither Docker nor OtherApps manage are refused.
func loadApp(c *gin.Context, managedOnly bool) (*repository.Application, bool) {
	var app repository.Application
	if err := repository.GetDB().Where("id = ?", c.Param("id")).First(&app).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Application not found"})
		return nil, false
	}
	if managedOnly && !isContainerApp(&app) && OtherApps == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": nativeAppError})
		return nil, false
	}
	return &app, true
}

// ListApplications returns all installed applications
func ListApplications(c *gin.Context) {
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch applications"})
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

// GetApplication returns a specific application by ID
func GetApplication(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}

	description := "Containerized application managed by Docker Compose"
	webserver := "proxy"
	processManager := "docker-compose"
	commands := make(map[string]interface{})

	if !isContainerApp(app) {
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

// GetApplicationStatus returns the current status of an application. For container apps it asks
// docker, also for the state of each container; other apps have their recorded status.
func GetApplicationStatus(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}
	result := ApplicationStatus{Status: app.Status, LastChecked: time.Now().Format(time.RFC3339)}
	if isContainerApp(app) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), dockerTimeout)
		defer cancel()
		status, containers, err := liveStatus(ctx, app)
		if err != nil {
			status, result.Error = StatusUnknown, err.Error()
		}
		if app.Status != StatusInstalling && app.Status != StatusFailed {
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

// StreamApplicationStatuses sends the status of every application as server-sent events: all of
// them at first and again after every change.
func StreamApplicationStatuses(c *gin.Context) {
	changed, unsubscribe := statusChanges.subscribe()
	defer unsubscribe()
	keepAlive := time.NewTicker(25 * time.Second) // proxies close connections that stay silent
	defer keepAlive.Stop()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")

	send := func() bool {
		statuses := []struct {
			ID     uint   `json:"id"`
			Status string `json:"status"`
		}{}
		if err := repository.GetDB().Model(&repository.Application{}).Order("id").Find(&statuses).Error; err != nil {
			return false
		}
		data, err := json.Marshal(statuses)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}

	if !send() {
		return
	}
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-changed:
			if !send() {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(c.Writer, ": keep-alive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}

// GetApplicationConfig returns the stored variables of an application
func GetApplicationConfig(c *gin.Context) {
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

// UpdateApplication updates an application's stored variables
func UpdateApplication(c *gin.Context) {
	var req struct {
		Path      string            `json:"path" binding:"required"`
		Variables map[string]string `json:"variables"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	db := repository.GetDB()
	var app repository.Application
	if err := db.Where("path = ?", req.Path).First(&app).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Application not found"})
		return
	}

	if req.Variables != nil {
		variablesJSON, _ := json.Marshal(req.Variables)
		app.Variables = string(variablesJSON)
	}
	app.UpdatedAt = time.Now()
	if err := db.Model(&app).Select("variables", "updated_at").Updates(&app).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update application"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Application updated successfully",
		"data":    app,
	})
}

// ExecuteApplicationCommand runs a lifecycle action (start, stop, restart) on the compose stack
func ExecuteApplicationCommand(commandName string) gin.HandlerFunc {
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

		var output string
		var err error
		if isContainerApp(app) {
			output, err = RunContainerLifecycleCommand(app, commandName)
		} else {
			output, err = OtherApps.Run(app, commandName, nil)
		}
		if isContainerApp(app) {
			refreshAfterAction(app) // also after a failure, which may have stopped a part of the app
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   fmt.Sprintf("Failed to execute lifecycle command '%s'", commandName),
				"details": err.Error(),
				"output":  output,
			})
			return
		}

		if !isContainerApp(app) {
			_ = storeStatus(app, statusAfter[commandName])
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
		log.Printf("[status] %s: %v", app.Title, err)
	}
}

// DeleteApplication removes the compose stack and, unless keep_data is set, its files, volumes and web config
func DeleteApplication(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}

	keepData := c.Query("keep_data") == "true"
	if !isContainerApp(app) && OtherApps != nil {
		message, err := OtherApps.Delete(app, keepData)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete application", "details": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": message})
		return
	}
	if !isContainerApp(app) {
		// Only the record: removing a native app's runtime, database and files needs the legacy release.
		if err := repository.GetDB().Delete(app).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove application record", "details": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Application record removed. Its files, database and processes were left on the server.",
		})
		return
	}

	if err := DeleteContainerAppInternal(app, keepData); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to delete container app",
			"details": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Application deleted successfully",
	})
}

// UpdateApplicationManifest pulls the latest template and runs its update steps
func UpdateApplicationManifest(c *gin.Context) {
	app, ok := loadApp(c, true)
	if !ok {
		return
	}

	response := gin.H{"success": true, "message": "Application updated successfully"}
	if isContainerApp(app) {
		steps, err := UpdateContainerAppInternal(app)
		refreshAfterAction(app)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "Failed to update container app",
				"details": err.Error(),
			})
			return
		}
		response["steps"] = steps
	} else {
		output, err := OtherApps.Update(app)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update application", "details": err.Error()})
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

// RunApplicationCommand executes a manifest command inside the application's container
func RunApplicationCommand(c *gin.Context) {
	var req struct {
		Command string            `json:"command" binding:"required"`
		Args    map[string]string `json:"args,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	app, ok := loadApp(c, true)
	if !ok {
		return
	}

	var output string
	var err error
	if isContainerApp(app) {
		output, err = RunContainerAppCommandInternal(app, req.Command, req.Args)
	} else {
		output, err = OtherApps.Run(app, req.Command, req.Args)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to execute command",
			"details": err.Error(),
			"output":  output,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Command '%s' executed successfully", req.Command),
		"output":  output,
	})
}

// GetApplicationLogs returns the compose stack's logs
func GetApplicationLogs(c *gin.Context) {
	app, ok := loadApp(c, true)
	if !ok {
		return
	}

	var output string
	var err error
	if isContainerApp(app) {
		output, err = GetContainerAppLogsInternal(app, c.Query("lines"))
	} else {
		output, err = OtherApps.Logs(app, c.Query("lines"))
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to fetch logs",
			"details": err.Error(),
			"output":  output,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"logs":    output,
	})
}

// ListEditableFiles lists files of an application that can be edited in the UI.
// Container apps have none: their compose file and .env are rewritten on every update.
func ListEditableFiles(c *gin.Context) {
	app, ok := loadApp(c, false)
	if !ok {
		return
	}
	files := []string{}
	if !isContainerApp(app) && OtherApps != nil {
		var err error
		if files, err = OtherApps.EditableFiles(app); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list editable files", "details": err.Error()})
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
	if !isContainerApp(app) {
		if OtherApps == nil {
			return fmt.Errorf("%s", nativeAppError)
		}
		cfg, err := OtherApps.WebConfig(app)
		if err != nil {
			return err
		}
		return webservers.CreateWebConfigs(cfg)
	}

	var containerApp repository.ContainerApp
	if err := repository.GetDB().Where("application_id = ?", app.ID).First(&containerApp).Error; err != nil {
		return fmt.Errorf("container metadata not found: %w", err)
	}

	return webservers.CreateWebConfigs(webservers.WebConfig{
		Domain:          app.Domain,
		RootPath:        app.Path,
		EnableGzip:      true,
		EnableCache:     true,
		ReverseProxyURL: fmt.Sprintf("http://127.0.0.1:%d", containerApp.HostPort),
	})
}

// RepublishApplicationWebConfig regenerates and deploys the application's web server config
func RepublishApplicationWebConfig(c *gin.Context) {
	app, ok := loadApp(c, true)
	if !ok {
		return
	}
	if app.Domain == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This application has no domain configured (Direct TCP/IP service)"})
		return
	}

	err := ConfigureAppWebserver(app)
	if webservers.IsCaddyUnavailable(err) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Failed to republish web server configuration",
			"details": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Web server configuration republished and reloaded successfully",
	})
}
