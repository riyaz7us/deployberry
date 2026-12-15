package webservers

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// StepResult reports one step of a Caddy action to the UI.
type StepResult struct {
	Label  string `json:"label"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// The script is a constant: nothing from a request reaches the shell.
const caddyInstallScript = `
set -e
if command -v apt-get >/dev/null 2>&1; then
  apt-get install -y debian-keyring debian-archive-keyring apt-transport-https curl gnupg
  curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor --yes -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
  apt-get update -y
  apt-get install -y caddy
elif command -v dnf >/dev/null 2>&1; then
  dnf install -y 'dnf-command(copr)'
  dnf copr enable -y @caddy/caddy
  dnf install -y caddy
else
  echo "No supported package manager found (apt-get or dnf)" >&2
  exit 1
fi
`

const caddyUninstallScript = `
if command -v apt-get >/dev/null 2>&1; then
  apt-get remove --purge -y caddy
  rm -f /etc/apt/sources.list.d/caddy-stable.list /usr/share/keyrings/caddy-stable-archive-keyring.gpg
elif command -v dnf >/dev/null 2>&1; then
  dnf remove -y caddy
  dnf copr remove -y @caddy/caddy
fi
`

func runStep(label string, name string, args ...string) StepResult {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	out, err := cmd.CombinedOutput()
	res := StepResult{Label: label, Output: strings.TrimSpace(string(out))}
	if err != nil {
		res.Error = err.Error()
	}
	return res
}

// freePort stops whatever listens on a TCP port, so that Caddy can bind it.
// Only listeners: without the state filter lsof also returns processes connected to the port elsewhere.
func freePort(port int) StepResult {
	label := fmt.Sprintf("Free port %d", port)
	out, err := exec.Command("lsof", "-ti", fmt.Sprintf("tcp:%d", port), "-sTCP:LISTEN").Output()
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return StepResult{Label: label, Output: "port is free"}
	}
	var killed []string
	for _, field := range strings.Fields(string(out)) {
		pid, _ := strconv.Atoi(field)
		if pid <= 0 || pid == os.Getpid() {
			continue
		}
		if proc, err := os.FindProcess(pid); err == nil && proc.Kill() == nil {
			killed = append(killed, field)
		}
	}
	return StepResult{Label: label, Output: "stopped processes: " + strings.Join(killed, ", ")}
}

// run executes steps in order and stops at the first failure.
func run(steps ...func() StepResult) ([]StepResult, error) {
	var results []StepResult
	for _, step := range steps {
		r := step()
		results = append(results, r)
		if r.Error != "" {
			// The step's output is in the results, which the UI shows
			return results, errs.Newf("%s failed: %s", r.Label, r.Error)
		}
	}
	return results, nil
}

func systemctl(label string, args ...string) func() StepResult {
	return func() StepResult { return runStep(label, "systemctl", args...) }
}

func freePorts() StepResult {
	r80, r443 := freePort(80), freePort(443)
	return StepResult{Label: "Free ports 80 and 443", Output: r80.Output + "; " + r443.Output}
}

// InstallCaddy installs Caddy from its official repository and starts it.
func InstallCaddy() ([]StepResult, error) {
	steps, err := run(
		func() StepResult { return runStep("Install Caddy", "bash", "-c", caddyInstallScript) },
		freePorts,
		systemctl("Enable and start Caddy", "enable", "--now", "caddy"),
	)
	if err != nil {
		return steps, err
	}

	db := repository.GetDB()
	record := repository.WebServer{Type: "caddy"}
	_ = db.Where("type = ?", "caddy").FirstOrCreate(&record).Error
	record.Name = "caddy"
	record.Version = "installed"
	record.Status = "installed"
	record.Active = true
	record.Port = 80
	record.SSLPort = 443
	record.ConfigDir = "/etc/caddy"
	db.Save(&record)

	return publishSaved(steps)
}

// publishSaved adds the step that publishes saved sites. Caddy itself works even when it fails.
func publishSaved(steps []StepResult) ([]StepResult, error) {
	res := deploySavedSites()
	steps = append(steps, res)
	if res.Error != "" {
		return steps, errs.Newf("Caddy is running, but some domains could not be published: %s", res.Error)
	}
	return steps, nil
}

// CaddyAction runs start, stop, restart, reload or uninstall on Caddy.
func CaddyAction(action string) ([]StepResult, error) {
	var steps []StepResult
	var err error
	switch action {
	case "start":
		steps, err = run(freePorts, systemctl("Start Caddy", "start", "caddy"))
	case "stop":
		steps, err = run(systemctl("Stop Caddy", "stop", "caddy"))
	case "restart":
		steps, err = run(systemctl("Restart Caddy", "restart", "caddy"))
	case "reload":
		steps, err = run(systemctl("Reload Caddy", "reload", "caddy"))
	case "uninstall":
		_ = runStep("Stop Caddy", "systemctl", "disable", "--now", "caddy")
		steps, err = run(func() StepResult { return runStep("Uninstall Caddy", "bash", "-c", caddyUninstallScript) })
	default:
		return nil, errs.Newf("Unknown action %q", action)
	}
	if err != nil {
		return steps, err
	}

	db := repository.GetDB()
	switch action {
	case "uninstall":
		db.Where("type = ?", "caddy").Delete(&repository.WebServer{})
	case "start", "restart", "reload":
		db.Model(&repository.WebServer{}).Where("type = ?", "caddy").Update("active", true)
	case "stop":
		db.Model(&repository.WebServer{}).Where("type = ?", "caddy").Update("active", false)
	}
	if action == "start" {
		return publishSaved(steps)
	}
	return steps, nil
}
