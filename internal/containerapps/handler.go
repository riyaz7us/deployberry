package containerapps

import (
	"net/http"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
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

// listRegistryHandler handles listing available container manifests
func listRegistryHandler(c *gin.Context) {
	index, err := FetchRegistryIndex()
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "apps": index})
}

// getRequirementsHandler details requirements and variables for container installs
func getRequirementsHandler(c *gin.Context) {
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
			errs.Respond(c, http.StatusNotFound, err)
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success":          true,
		"app":              m.DisplayName,
		"icon":             m.Icon,
		"variables":        m.Variables,
		"webserver":        m.Webserver,
		"docker_installed": docker.Installed(),
	})
}

// findAppByPath finds the application in a folder, or answers with an error.
func findAppByPath(c *gin.Context, appPath string) (*repository.Application, bool) {
	app, err := repository.FindAppByPath(appPath)
	if err != nil {
		failLookup(c, err)
		return nil, false
	}
	return app, true
}

// updateHandler triggers container update steps
func updateHandler(c *gin.Context) {
	var req AppActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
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
	steps, err := updateContainerApp(app)
	refreshAfterAction(app)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err, gin.H{"steps": steps})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Updated successfully", "steps": steps})
}

// deleteHandler stops containers and purges records
func deleteHandler(c *gin.Context) {
	var req AppActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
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
	if err := deleteContainerApp(app, c.Query("keep_data") == "true"); err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Application deleted successfully"})
}

// commandHandler runs commands inside the container
func commandHandler(c *gin.Context) {
	var req CommandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	app, ok := findAppByPath(c, req.AppPath)
	if !ok {
		return
	}

	argsMap := map[string]string{
		"ARGS": req.Args,
	}

	output, err := runContainerAppCommand(app, req.Command, argsMap)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err, gin.H{"output": output})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "output": output})
}
