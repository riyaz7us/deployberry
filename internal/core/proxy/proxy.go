// Package proxy serves the HTTP API for Caddy and the site configurations it proxies.
package proxy

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"

	"github.com/gin-gonic/gin"
)

func InstallCaddy(c *gin.Context) {
	steps, err := webservers.InstallCaddy()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Caddy installed", "steps": steps})
}

func CaddyAction(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		steps, err := webservers.CaddyAction(action)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("Caddy %s successful", action), "steps": steps})
	}
}

// CaddyStatus reports installation and service state. success means the check ran,
// so that the UI also shows a stopped or missing Caddy.
func CaddyStatus(c *gin.Context) {
	s := webservers.GetCaddyStatus()
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"installed": s.Installed,
		"active":    s.Active,
		"version":   s.Version,
		"output":    s.Output,
	})
}

func ListSites(c *gin.Context) {
	var webConfigs []repository.WebConfig
	if err := repository.GetDB().Find(&webConfigs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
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

func CreateSite(c *gin.Context) {
	var cfg webservers.WebConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if cfg.RootPath == "" {
		cfg.RootPath = "/var/www/html"
	}
	if err := cfg.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	err := webservers.CreateWebConfigs(cfg)
	if webservers.IsCaddyUnavailable(err) {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration saved", "warning": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration created successfully"})
}

// DeploySite writes a stored configuration to Caddy again. The recreate route does the same:
// Caddy's file for a site is always rewritten whole.
func DeploySite(c *gin.Context) {
	err := webservers.Redeploy(c.Param("domain"))
	if errors.Is(err, webservers.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Configuration not found"})
		return
	}
	if webservers.IsCaddyUnavailable(err) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Deployment failed", "details": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration deployed successfully"})
}

func DeleteSite(c *gin.Context) {
	webservers.DeleteWebConfigInternal(c.Param("domain"))
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration deleted"})
}
