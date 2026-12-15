package webservers

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

// WebConfig holds the parameters for a domain's Caddy site.
type WebConfig struct {
	Domain          string `json:"domain"`            // e.g. "example.com"
	RootPath        string `json:"root_path"`         // directory served as static files, e.g. "/var/www/html/example.com"
	ReverseProxyURL string `json:"reverse_proxy_url"` // e.g. "http://127.0.0.1:9000". If empty, only static files are served.
	PHPVersion      string `json:"php_version"`       // legacy/native: PHP-FPM version served with php_fastcgi, e.g. "8.2"
	EnableGzip      bool   `json:"enable_gzip"`
	EnableCache     bool   `json:"enable_cache"`
}

var domainRegex = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$`)

// ValidDomain reports whether a domain is safe to use as a file name and a Caddy site address.
func ValidDomain(domain string) bool {
	return domainRegex.MatchString(domain)
}

// Validate rejects values that could escape the config directory or inject Caddyfile directives.
func (cfg WebConfig) Validate() error {
	if !ValidDomain(cfg.Domain) {
		return errs.Newf("Invalid domain %q", cfg.Domain)
	}
	for _, v := range []string{cfg.RootPath, cfg.ReverseProxyURL, cfg.PHPVersion} {
		if strings.ContainsAny(v, "{}\n\r\t #") {
			return errs.Newf("Invalid value %q: spaces, braces and # are not allowed", v)
		}
	}
	return nil
}

// The site is saved, but its domain does not work yet. Installing or starting Caddy publishes it.
var (
	ErrCaddyNotInstalled = errors.New("Caddy is not installed, so the domain does not work yet. Install Caddy from the Caddy Manager page or with `deployberry install-caddy`; saved domains are then published automatically")
	ErrCaddyNotRunning   = errors.New("Caddy is not running, so the domain does not work yet. Start Caddy from the Caddy Manager page or with `systemctl start caddy`")
)

// IsCaddyUnavailable reports whether a site was saved but could not be published for lack of a running Caddy.
func IsCaddyUnavailable(err error) bool {
	return errors.Is(err, ErrCaddyNotInstalled) || errors.Is(err, ErrCaddyNotRunning)
}

// CreateWebConfigs saves the site and publishes it through Caddy. It returns nil only when Caddy
// has loaded the site; see IsCaddyUnavailable for sites that were saved for later.
func CreateWebConfigs(cfg WebConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := SaveWebConfig(cfg); err != nil {
		return err
	}
	return DeployCaddyConfig(cfg)
}

// deploySavedSites publishes every stored site, for a Caddy that was just installed or started.
func deploySavedSites() StepResult {
	res := StepResult{Label: "Publish saved domains"}
	var records []repository.WebConfig
	if err := repository.GetDB().Order("domain").Find(&records).Error; err != nil {
		res.Error = err.Error()
		return res
	}
	var published, failed []string
	for _, r := range records {
		if err := DeployCaddyConfig(fromRecord(r)); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", r.Domain, err))
		} else {
			published = append(published, r.Domain)
		}
	}
	res.Output = "no saved domains"
	if len(records) > 0 {
		res.Output = "published: " + strings.Join(published, ", ")
	}
	res.Error = strings.Join(failed, "\n")
	return res
}

// DeleteWebConfigInternal removes a domain's stored and deployed configuration and reloads Caddy.
func DeleteWebConfigInternal(domain string) {
	if !ValidDomain(domain) {
		return
	}
	repository.GetDB().Where("domain = ?", domain).Delete(&repository.WebConfig{})
	os.Remove(fmt.Sprintf("%s/caddy_%s", globals.WEBCONFIGS_DIR, domain))
	os.Remove(fmt.Sprintf("%s/%s", CADDY_CONF_DIR, domain))
	if shell.IsServiceActive("caddy") {
		_ = reloadCaddy()
	}
}

// SaveWebConfig stores the configuration in the database and in the local config directory.
func SaveWebConfig(cfg WebConfig) error {
	if err := os.MkdirAll(globals.WEBCONFIGS_DIR, 0755); err != nil {
		return errs.Wrapf(err, "Failed to create the directory %s", globals.WEBCONFIGS_DIR)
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
	record.PHPVersion = cfg.PHPVersion
	record.EnableGzip = cfg.EnableGzip
	record.EnableCache = cfg.EnableCache
	record.WebServer = "caddy"
	if err := db.Save(&record).Error; err != nil {
		return errs.Wrapf(err, "Failed to save the configuration of %s", cfg.Domain)
	}

	path := fmt.Sprintf("%s/caddy_%s", globals.WEBCONFIGS_DIR, cfg.Domain)
	return errs.Wrapf(os.WriteFile(path, []byte(caddyConfig), 0644), "Failed to write %s", path)
}

func reloadCaddy() error {
	res := runStep("Reload Caddy", "caddy", "reload", "--config", "/etc/caddy/Caddyfile")
	if res.Error != "" {
		// Caddy's output says what is wrong with the configuration
		return errs.Newf("Caddy rejected the configuration: %s\n%s", res.Error, res.Output)
	}
	return nil
}

func fromRecord(r repository.WebConfig) WebConfig {
	return WebConfig{
		Domain:          r.Domain,
		RootPath:        r.RootPath,
		ReverseProxyURL: r.ReverseProxyURL,
		PHPVersion:      r.PHPVersion,
		EnableGzip:      r.EnableGzip,
		EnableCache:     r.EnableCache,
	}
}

// ErrNotFound is returned for a domain that has no stored configuration.
var ErrNotFound = errors.New("configuration not found")

// Redeploy writes a stored configuration to Caddy again and reloads it.
func Redeploy(domain string) error {
	var record repository.WebConfig
	if err := repository.GetDB().Where("domain = ?", domain).First(&record).Error; err != nil {
		return ErrNotFound
	}
	return DeployCaddyConfig(fromRecord(record))
}
