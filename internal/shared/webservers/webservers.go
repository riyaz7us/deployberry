package webservers

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"

	"github.com/gin-gonic/gin"
)

// WebConfig holds the parameters for a domain's Caddy site.
type WebConfig struct {
	Domain          string `json:"domain"`            // e.g. "example.com"
	RootPath        string `json:"root_path"`         // directory served as static files, e.g. "/var/www/html/example.com"
	ReverseProxyURL string `json:"reverse_proxy_url"` // e.g. "http://127.0.0.1:9000". If empty, only static files are served.
	EnableGzip      bool   `json:"enable_gzip"`
	EnableCache     bool   `json:"enable_cache"`
}

var domainRegex = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$`)

// ValidDomain reports whether a domain is safe to use as a file name and a Caddy site address.
func ValidDomain(domain string) bool {
	return domainRegex.MatchString(domain)
}

// validate rejects values that could escape the config directory or inject Caddyfile directives.
func (cfg WebConfig) validate() error {
	if !ValidDomain(cfg.Domain) {
		return fmt.Errorf("invalid domain %q", cfg.Domain)
	}
	for _, v := range []string{cfg.RootPath, cfg.ReverseProxyURL} {
		if strings.ContainsAny(v, "{}\n\r\t #") {
			return fmt.Errorf("invalid value %q: spaces, braces and # are not allowed", v)
		}
	}
	return nil
}

// CreateWebConfigs saves the site and deploys it to Caddy when Caddy is installed.
func CreateWebConfigs(cfg WebConfig) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	if err := SaveWebConfig(cfg); err != nil {
		return err
	}
	if IsCaddyAvailable() {
		return DeployCaddyConfig(cfg)
	}
	return nil
}

// DeleteWebConfigInternal removes a domain's stored and deployed configuration and reloads Caddy.
func DeleteWebConfigInternal(domain string) {
	if !ValidDomain(domain) {
		return
	}
	repository.GetDB().Where("domain = ?", domain).Delete(&repository.WebConfig{})
	os.Remove(fmt.Sprintf("%s/caddy_%s", globals.WEBCONFIGS_DIR, domain))
	os.Remove(fmt.Sprintf("%s/%s", CADDY_CONF_DIR, domain))
	reloadCaddy()
}

// SaveWebConfig stores the configuration in the database and in the local config directory.
func SaveWebConfig(cfg WebConfig) error {
	if err := os.MkdirAll(globals.WEBCONFIGS_DIR, 0755); err != nil {
		return err
	}
	caddyConfig, err := GenerateCaddyConfig(cfg)
	if err != nil {
		return err
	}

	db := repository.GetDB()
	var record repository.WebConfig
	db.Where("domain = ?", cfg.Domain).FirstOrInit(&record)
	record.Domain = cfg.Domain
	record.RootPath = cfg.RootPath
	record.ReverseProxyURL = cfg.ReverseProxyURL
	record.EnableGzip = cfg.EnableGzip
	record.EnableCache = cfg.EnableCache
	record.WebServer = "caddy"
	if err := db.Save(&record).Error; err != nil {
		return err
	}

	return os.WriteFile(fmt.Sprintf("%s/caddy_%s", globals.WEBCONFIGS_DIR, cfg.Domain), []byte(caddyConfig), 0644)
}

func reloadCaddy() {
	if shell.IsServiceActive("caddy") {
		_ = runStep("Reload Caddy", "caddy", "reload", "--config", "/etc/caddy/Caddyfile")
	}
}

func fromRecord(r repository.WebConfig) WebConfig {
	return WebConfig{
		Domain:          r.Domain,
		RootPath:        r.RootPath,
		ReverseProxyURL: r.ReverseProxyURL,
		EnableGzip:      r.EnableGzip,
		EnableCache:     r.EnableCache,
	}
}

// --- Gin Handlers ---

func InstallCaddyHandler(c *gin.Context) {
	steps, err := InstallCaddy()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Caddy installed", "steps": steps})
}

func CaddyActionHandler(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		steps, err := CaddyAction(action)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("Caddy %s successful", action), "steps": steps})
	}
}

func WebConfigList(c *gin.Context) {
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

// WebConfigDeploy writes a stored configuration to Caddy again.
// The recreate route does the same: Caddy's file is always rewritten whole.
func WebConfigDeploy(c *gin.Context) {
	var record repository.WebConfig
	if err := repository.GetDB().Where("domain = ?", c.Param("domain")).First(&record).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Configuration not found"})
		return
	}
	if !IsCaddyAvailable() {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Deployment failed", "details": "caddy: not installed"})
		return
	}
	if err := DeployCaddyConfig(fromRecord(record)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Deployment failed", "details": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration deployed successfully"})
}

func WebConfigDelete(c *gin.Context) {
	DeleteWebConfigInternal(c.Param("domain"))
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration deleted"})
}

func WebConfigCreate(c *gin.Context) {
	var cfg WebConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if cfg.RootPath == "" {
		cfg.RootPath = "/var/www/html"
	}
	if err := cfg.validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err := CreateWebConfigs(cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Configuration created successfully"})
}
