package webservers

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

// Caddy runs as a container that the panel manages. It uses the host's network, so it binds 80 and
// 443 itself and reaches apps on 127.0.0.1:<host port>. Its configuration stays in /etc/caddy, and its
// certificates in caddyStateDir, so that both survive the container. Servers without Docker keep the
// Caddy system package ("system" mode).

const (
	caddyContainer = "deployberry-caddy"
	caddyImage     = "caddy:2.10"
	caddyfilePath  = "/etc/caddy/Caddyfile"
	caddyStateDir  = "/var/lib/deployberry/caddy"
	// Where the system package keeps its certificates
	systemCaddyData = "/var/lib/caddy/.local/share/caddy"
)

// dockerMode reports whether Caddy runs in Docker. Without Docker, the system package is used.
func dockerMode() bool {
	_, err := exec.LookPath("docker")
	return err == nil
}

// containerState reports whether the Caddy container exists and runs.
func containerState() (exists, running bool) {
	out, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", caddyContainer).Output()
	if err != nil {
		return false, false
	}
	return true, strings.TrimSpace(string(out)) == "true"
}

// caddyRunning reports whether Caddy runs, in Docker or as the system service.
func caddyRunning() bool {
	if dockerMode() {
		_, running := containerState()
		return running
	}
	return shell.IsServiceActive("caddy")
}

// PortsTakenError means that another program listens on 80 or 443, so Caddy cannot start.
type PortsTakenError struct{ Message string }

func (e *PortsTakenError) Error() string { return e.Message }

// IsPortsTaken reports whether err is a PortsTakenError.
func IsPortsTaken(err error) bool {
	var taken *PortsTakenError
	return errors.As(err, &taken)
}

// caddyPorts are the ports Caddy binds. Tests replace them.
var caddyPorts = []string{"80", "443"}

var listenerRegex = regexp.MustCompile(`\("([^"]+)",pid=(\d+)`)

// portsTaken returns a PortsTakenError when something listens on 80 or 443. Nothing is stopped.
func portsTaken() error {
	var taken []string
	for _, port := range caddyPorts {
		l, err := net.Listen("tcp", ":"+port)
		if err == nil {
			_ = l.Close()
			continue
		}
		owner := "another program"
		if out, err := exec.Command("ss", "-Htlnp", "sport = :"+port).Output(); err == nil {
			if m := listenerRegex.FindStringSubmatch(string(out)); m != nil {
				owner = fmt.Sprintf("%s (pid %s)", m[1], m[2])
			}
		}
		taken = append(taken, fmt.Sprintf("Port %s is used by %s", port, owner))
	}
	if len(taken) == 0 {
		return nil
	}
	return &PortsTakenError{strings.Join(taken, ". ") + ". Stop it to let Caddy start."}
}

// prepareCaddyConfig creates the Caddyfile, which imports every site file, and the folders that the
// container mounts.
func prepareCaddyConfig() error {
	for _, dir := range []string{CADDY_CONF_DIR, filepath.Join(caddyStateDir, "data"), filepath.Join(caddyStateDir, "config")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return errs.Wrapf(err, "Failed to create the directory %s", dir)
		}
	}
	// Caddy refuses an import whose glob matches nothing
	placeholderPath := filepath.Join(CADDY_CONF_DIR, "placeholder.conf")
	if _, err := os.Stat(placeholderPath); os.IsNotExist(err) {
		_ = os.WriteFile(placeholderPath, []byte("# Placeholder config to prevent Caddy glob errors\n"), 0644)
	}
	return ensureCaddyfileImports()
}

// systemCaddyEnabled reports whether the Caddy system package's service is enabled or running.
func systemCaddyEnabled() bool {
	return exec.Command("systemctl", "is-enabled", "--quiet", "caddy").Run() == nil || shell.IsServiceActive("caddy")
}

// migrateSystemCaddy stops and disables the Caddy system package and copies its certificates to the
// container's data folder, unless that has some already. The package stays installed.
func migrateSystemCaddy() []StepResult {
	steps := []StepResult{runStep("Stop the Caddy system service", "systemctl", "disable", "--now", "caddy")}
	target := filepath.Join(caddyStateDir, "data", "caddy")
	if entries, _ := os.ReadDir(target); len(entries) > 0 {
		return steps
	}
	if _, err := os.Stat(systemCaddyData); err != nil {
		return steps
	}
	if err := os.MkdirAll(target, 0755); err != nil {
		return append(steps, StepResult{Label: "Copy certificates", Error: err.Error()})
	}
	return append(steps, runStep("Copy certificates", "cp", "-a", systemCaddyData+"/.", target))
}

// startContainer starts the Caddy container, creating it if needed. It fails with a PortsTakenError
// when another program holds 80 or 443.
func startContainer() ([]StepResult, error) {
	var steps []StepResult
	exists, running := containerState()
	if running {
		return []StepResult{{Label: "Start Caddy", Output: "already running"}}, nil
	}
	if !exists && systemCaddyEnabled() {
		steps = append(steps, migrateSystemCaddy()...)
	}
	if err := prepareCaddyConfig(); err != nil {
		return steps, err
	}
	if err := portsTaken(); err != nil {
		return append(steps, StepResult{Label: "Check ports 80 and 443", Error: err.Error()}), err
	}
	step := runStep("Start Caddy", "docker", "start", caddyContainer)
	if !exists {
		step = runStep("Start Caddy", "docker", "run", "-d", "--name", caddyContainer,
			"--restart", "unless-stopped", "--network", "host",
			"-v", "/etc/caddy:/etc/caddy:ro",
			"-v", filepath.Join(caddyStateDir, "data")+":/data",
			"-v", filepath.Join(caddyStateDir, "config")+":/config",
			caddyImage)
	}
	steps = append(steps, step)
	if step.Error != "" {
		return steps, errs.Newf("Caddy could not be started: %s", step.Output)
	}
	return steps, nil
}

// installContainer makes sure Docker is installed and starts Caddy.
func installContainer() ([]StepResult, error) {
	steps := []StepResult{{Label: "Install Docker", Output: "installed"}}
	if err := docker.Install(); err != nil {
		steps[0].Output, steps[0].Error = "", err.Error()
		return steps, err
	}
	more, err := startContainer()
	return append(steps, more...), err
}

// containerAction runs start, stop, restart, reload or uninstall on the Caddy container.
func containerAction(action string) ([]StepResult, error) {
	exists, running := containerState()
	switch action {
	case "start":
		return startContainer()
	case "restart":
		if !running {
			return startContainer()
		}
		return run(func() StepResult { return runStep("Restart Caddy", "docker", "restart", caddyContainer) })
	case "stop":
		if !exists {
			return nil, nil
		}
		return run(func() StepResult { return runStep("Stop Caddy", "docker", "stop", caddyContainer) })
	case "reload":
		return run(func() StepResult { return reloadStep() })
	case "uninstall":
		if !exists {
			return nil, nil
		}
		// Certificates stay in caddyStateDir for a later install
		return run(func() StepResult { return runStep("Remove the Caddy container", "docker", "rm", "-f", caddyContainer) })
	}
	return nil, errs.Newf("Unknown action %q", action)
}

// MigrateCaddy moves a server from the Caddy system package to the Caddy container, keeping its
// certificates. It runs when the panel starts and does nothing on servers without Docker, without the
// package, or that have the container already.
func MigrateCaddy() {
	if !dockerMode() || !systemCaddyEnabled() {
		return
	}
	if exists, _ := containerState(); exists {
		return
	}
	steps, err := startContainer()
	if err == nil {
		steps, err = publishSaved(steps)
	}
	for _, s := range steps {
		log.Printf("[caddy] %s: %s %s", s.Label, s.Output, s.Error)
	}
	if err != nil {
		errs.Log("[caddy] Moving Caddy into Docker:", err)
	}
}

// containerStatus reports the Caddy container's state, and why it does not run.
func containerStatus() CaddyStatus {
	exists, running := containerState()
	status := CaddyStatus{Installed: exists, Active: running, Mode: "docker"}
	switch {
	case !exists:
		status.Error = "Caddy is not installed"
	case running:
		if out, err := exec.Command("docker", "exec", caddyContainer, "caddy", "version").Output(); err == nil {
			if m := versionRegex.FindStringSubmatch(string(out)); len(m) >= 2 {
				status.Version = m[1]
			}
		}
	default:
		status.Error = "Caddy is stopped"
		if err := portsTaken(); err != nil {
			status.Error = err.Error()
		}
	}
	if exists {
		out, _ := exec.Command("docker", "logs", "--tail", "20", caddyContainer).CombinedOutput()
		status.Output = string(out)
	}
	return status
}
