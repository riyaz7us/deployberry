package webservers

import (
	"os"
	"os/exec"

	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

// StepResult reports one step of a Caddy action to the UI.
type StepResult struct {
	Label  string `json:"label"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// The script is a constant: nothing from a request reaches the shell.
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

// InstallCaddy makes sure Docker is installed, starts the Caddy container and publishes the saved
// sites. A Caddy system package is stopped and its certificates are taken over.
func InstallCaddy() ([]StepResult, error) {
	steps, err := installContainer()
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

// CaddyAction runs start, stop, restart, reload or uninstall on Caddy. Start and restart fail with a
// PortsTakenError when another program holds 80 or 443; nothing is stopped for Caddy.
func CaddyAction(action string) ([]StepResult, error) {
	var steps []StepResult
	var err error
	switch {
	case dockerMode():
		steps, err = containerAction(action)
	case action == "start" || action == "restart":
		if !shell.IsServiceActive("caddy") {
			if err := portsTaken(); err != nil {
				return []StepResult{{Label: "Check ports 80 and 443", Error: err.Error()}}, err
			}
		}
		steps, err = run(systemctl(strings.ToUpper(action[:1])+action[1:]+" Caddy", action, "caddy"))
	case action == "stop":
		steps, err = run(systemctl("Stop Caddy", "stop", "caddy"))
	case action == "reload":
		steps, err = run(systemctl("Reload Caddy", "reload", "caddy"))
	case action == "uninstall":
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
