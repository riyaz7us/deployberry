package webservers

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"text/template"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

const CADDY_CONF_DIR = "/etc/caddy/sites"

const caddyTemplate = `
{{.Domain}} {
    root * {{.RootPath}}
    
    {{if .ReverseProxyURL}}
    reverse_proxy {{.ReverseProxyURL}}
    {{end}}

    {{if .EnableGzip}}
    encode gzip
    {{end}}

    file_server
}
`

func GenerateCaddyConfig(cfg WebConfig) (string, error) {
	tmpl, err := template.New("caddy").Parse(caddyTemplate)
	if err != nil {
		return "", errs.Wrap(err, "Failed to parse the Caddy configuration template")
	}
	var tpl bytes.Buffer
	if err := tmpl.Execute(&tpl, cfg); err != nil {
		return "", errs.Wrapf(err, "Failed to generate the Caddy configuration of %s", cfg.Domain)
	}
	return tpl.String(), nil
}

// DeployCaddyConfig writes the site to Caddy's configuration and loads it. A site that Caddy rejects
// is taken out again: it would block every later reload, and with it all other sites.
func DeployCaddyConfig(cfg WebConfig) error {
	if !IsCaddyAvailable() {
		return ErrCaddyNotInstalled
	}
	caddyConfig, err := GenerateCaddyConfig(cfg)
	if err != nil {
		return err
	}

	if err := prepareCaddyConfig(); err != nil {
		return err
	}

	configPath := fmt.Sprintf("%s/%s", CADDY_CONF_DIR, cfg.Domain)
	previous, readErr := os.ReadFile(configPath)
	if err := os.WriteFile(configPath, []byte(caddyConfig), 0644); err != nil {
		return errs.Wrapf(err, "Failed to write the Caddy configuration file %s", configPath)
	}

	if !caddyRunning() {
		return ErrCaddyNotRunning // it loads the site when it starts
	}
	if err := reloadCaddy(); err != nil {
		if readErr == nil {
			_ = os.WriteFile(configPath, previous, 0644)
		} else {
			_ = os.Remove(configPath)
		}
		return err
	}
	return nil
}

// ensureCaddyfileImports ensures the main Caddyfile includes imports from sites directory
func ensureCaddyfileImports() error {
	// Read the current Caddyfile
	content, err := os.ReadFile(caddyfilePath)
	if err != nil && !os.IsNotExist(err) {
		return errs.Wrapf(err, "Failed to read %s", caddyfilePath)
	}

	caddyfileContent := string(content)

	// Check if import statement already exists
	importStatement := fmt.Sprintf("import %s/*", CADDY_CONF_DIR)
	if strings.Contains(caddyfileContent, importStatement) {
		return nil // Already has the import
	}

	// Add the import statement at the end
	var newContent string
	if len(caddyfileContent) > 0 && !strings.HasSuffix(caddyfileContent, "\n") {
		newContent = caddyfileContent + "\n\n" + importStatement + "\n"
	} else {
		newContent = caddyfileContent + "\n" + importStatement + "\n"
	}

	// Ensure target directory exists
	if err := os.MkdirAll("/etc/caddy", 0755); err != nil {
		return errs.Wrap(err, "Failed to create the directory /etc/caddy")
	}

	// Write back the updated Caddyfile
	if err := os.WriteFile(caddyfilePath, []byte(newContent), 0644); err != nil {
		return errs.Wrapf(err, "Failed to add the sites import to %s", caddyfilePath)
	}

	return nil
}

// IsCaddyAvailable reports whether Caddy is installed: its container exists, or without Docker, the
// system package.
func IsCaddyAvailable() bool {
	if dockerMode() {
		exists, _ := containerState()
		return exists
	}
	_, err := exec.LookPath("caddy")
	return err == nil
}

// CaddyStatus describes the installed Caddy.
type CaddyStatus struct {
	Installed bool   `json:"installed"`
	Active    bool   `json:"active"`
	Version   string `json:"version,omitempty"`
	Mode      string `json:"mode"`             // docker, or system for servers without Docker
	Error     string `json:"error,omitempty"`  // why Caddy does not run
	Output    string `json:"output,omitempty"` // the container's latest log lines, or systemctl status
}

var versionRegex = regexp.MustCompile(`v?([0-9]+\.[0-9]+\.[0-9]+)`)

// GetCaddyStatus reports whether Caddy is installed and running, and its version.
func GetCaddyStatus() CaddyStatus {
	if dockerMode() {
		return containerStatus()
	}
	if !IsCaddyAvailable() {
		return CaddyStatus{Mode: "system", Error: "Caddy is not installed"}
	}

	status := CaddyStatus{Installed: true, Active: shell.IsServiceActive("caddy"), Mode: "system"}
	if out, err := exec.Command("caddy", "version").Output(); err == nil {
		version := strings.TrimSpace(string(out))
		if m := versionRegex.FindStringSubmatch(version); len(m) >= 2 {
			version = m[1]
		}
		status.Version = version
	}
	out, _ := exec.Command("systemctl", "status", "caddy").CombinedOutput()
	status.Output = string(out)
	return status
}
