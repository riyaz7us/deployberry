package containerapps

import (
	"net/http"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

type CommandRequest struct {
	AppPath string `json:"app_path" binding:"required"`
	Command string `json:"command" binding:"required"`
	Args    string `json:"args"`
}

type AppActionRequest struct {
	AppPath string `json:"app_path" binding:"required"`
}

// ListRegistryHandler handles listing available container manifests
func ListRegistryHandler(c *gin.Context) {
	index, err := FetchRegistryIndex()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "apps": index})
}

// GetRequirementsHandler details requirements and variables for container installs
func GetRequirementsHandler(c *gin.Context) {
	slug := c.Param("slug")
	var m *manifest.Manifest
	var err error

	if slug == "custom" {
		m = &manifest.Manifest{
			Name:        "custom",
			DisplayName: "Custom Container App",
			Description: "Custom application built via Dockerfile, image, or compose",
		}
	} else {
		m, err = FetchManifest(slug)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success":          true,
		"app":              m.DisplayName,
		"icon":             m.Icon,
		"variables":        m.Variables,
		"webserver":        m.Webserver,
		"docker_installed": IsDockerInstalled(),
	})
}

// findAppByPath queries the application record by path or responds with 404
func findAppByPath(c *gin.Context, appPath string) (*repository.Application, bool) {
	db := repository.GetDB()
	var app repository.Application
	if err := db.Where("path = ?", appPath).First(&app).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "App not found"})
		return nil, false
	}
	return &app, true
}

// UpdateHandler triggers container update steps
func UpdateHandler(c *gin.Context) {
	var req AppActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	app, ok := findAppByPath(c, req.AppPath)
	if !ok {
		return
	}

	unlock, ok := lockForRequest(c, app.ID, "update")
	if !ok {
		return
	}
	defer unlock()
	steps, err := UpdateContainerAppInternal(app)
	refreshAfterAction(app)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Updated successfully", "steps": steps})
}

// DeleteHandler stops containers and purges records
func DeleteHandler(c *gin.Context) {
	var req AppActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	app, ok := findAppByPath(c, req.AppPath)
	if !ok {
		return
	}

	unlock, ok := lockForRequest(c, app.ID, "delete")
	if !ok {
		return
	}
	defer unlock()
	if err := DeleteContainerAppInternal(app, c.Query("keep_data") == "true"); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Application deleted successfully"})
}

// CommandHandler runs commands inside the container
func CommandHandler(c *gin.Context) {
	var req CommandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	app, ok := findAppByPath(c, req.AppPath)
	if !ok {
		return
	}

	argsMap := map[string]string{
		"ARGS": req.Args,
	}

	output, err := RunContainerAppCommandInternal(app, req.Command, argsMap)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "output": output})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "output": output})
}
