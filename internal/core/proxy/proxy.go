// Package proxy serves the HTTP API for Caddy and the site configurations it proxies.
package proxy

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"

	"github.com/gin-gonic/gin"
)

func InstallCaddy(c *gin.Context) {
	steps, err := webservers.InstallCaddy()
	if webservers.IsPortsTaken(err) {
		errs.Respond(c, http.StatusConflict, err, gin.H{"steps": steps})
		return
	}
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err, gin.H{"steps": steps})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Caddy installed", "steps": steps})
}

func CaddyAction(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		steps, err := webservers.CaddyAction(action)
		if webservers.IsPortsTaken(err) {
			errs.Respond(c, http.StatusConflict, err, gin.H{"steps": steps})
			return
		}
		if err != nil {
			errs.Respond(c, http.StatusInternalServerError, err, gin.H{"steps": steps})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("Caddy %s successful", action), "steps": steps})
	}
}

// CaddyStatus reports installation and service state. success means the check ran,
// so that the UI also shows a stopped or missing Caddy.
func CaddyStatus(c *gin.Context) {
	s := webservers.GetCaddyStatus()
	response := gin.H{
		"success":   true,
		"installed": s.Installed,
		"active":    s.Active,
		"version":   s.Version,
		"mode":      s.Mode,
		"output":    s.Output,
	}
	if s.Error != "" {
		response["error"] = s.Error
	}
	c.JSON(http.StatusOK, response)
}

func listSites(c *gin.Context) {
	var webConfigs []repository.WebConfig
	if err := repository.GetDB().Find(&webConfigs).Error; err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to list the site configurations"))
		return
	}

	configList := make([]gin.H, 0, len(webConfigs))
	for _, config := range webConfigs {
		configList = append(configList, gin.H{
			"domain":            config.Domain,
			"root_path":         config.RootPath,
			"reverse_proxy_url": config.ReverseProxyURL,
			"enable_gzip":       config.EnableGzip,
			"enable_cache":      config.EnableCache,
			"webserver":         config.WebServer,
			"ssl":               config.SSL,
			"created_at":        config.CreatedAt,
			"updated_at":        config.UpdatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "configs": configList})
}

func createSite(c *gin.Context) {
	var cfg webservers.WebConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	if cfg.RootPath == "" {
		cfg.RootPath = "/var/www/html"
	}
	if err := cfg.Validate(); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	err := webservers.CreateWebConfigs(cfg)
	if webservers.IsCaddyUnavailable(err) {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration saved", "warning": errs.Message(err)})
		return
	}
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration created successfully"})
}

// deploySite writes a stored configuration to Caddy again. The recreate route does the same:
// Caddy's file for a site is always rewritten whole.
func deploySite(c *gin.Context) {
	err := webservers.Redeploy(c.Param("domain"))
	if errors.Is(err, webservers.ErrNotFound) {
		errs.Fail(c, http.StatusNotFound, "Configuration not found")
		return
	}
	if webservers.IsCaddyUnavailable(err) {
		errs.Respond(c, http.StatusConflict, err)
		return
	}
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Deployment failed: %w", err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration deployed successfully"})
}

func deleteSite(c *gin.Context) {
	webservers.DeleteWebConfig(c.Param("domain"))
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration deleted"})
}
