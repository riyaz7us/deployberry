package appinstaller

import (
	"github.com/riyaz7us/deployberry/internal/native/appinstaller/manifest"
	"github.com/riyaz7us/deployberry/internal/native/processes"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
	"strings"
	"time"
)

// StepResult tracks the output and status of each executed command
type StepResult struct {
	Index  int
	Name   string
	Output string
	Error  error
}

// ─────────────────────────────────────────
// MAIN EXECUTION FLOWS
// ─────────────────────────────────────────

// RunInstall executes the full installation lifecycle defined in the manifest.
func RunInstall(m *manifest.Manifest, vars map[string]string) ([]StepResult, error) {
	var results []StepResult
	appName := vars["APP_NAME"]
	log.Printf("[executor] Installing app %s...", appName)
	installStart := time.Now()

	// 1. Install System Packages (Cross-platform)
	pkgStart := time.Now()
	if err := InstallSystemPackages(m.SystemPackages); err != nil {
		log.Printf("[executor] Stage 1/6 (Packages) failed after %v: %v", time.Since(pkgStart), err)
		return nil, fmt.Errorf("system packages failed: %w", err)
	}
	log.Printf("[executor] Stage 1/6 (Packages) completed in %v", time.Since(pkgStart))

	// 2. Acquire Tools
	toolsStart := time.Now()
	if err := AcquireTools(m.Tools); err != nil {
		log.Printf("[executor] Stage 2/6 (Tools) failed after %v: %v", time.Since(toolsStart), err)
		return nil, fmt.Errorf("tool acquisition failed: %w", err)
	}
	log.Printf("[executor] Stage 2/6 (Tools) completed in %v", time.Since(toolsStart))

	// 3. Deployment
	if m.Deploy.Default != "" || m.Deploy.Git != nil || m.Deploy.Upload || m.Deploy.Manual {
		deployStart := time.Now()
		selectedMethod := vars["DEPLOYMENT_METHOD"]
		if selectedMethod == "" {
			selectedMethod = m.Deploy.Default
		}
		if selectedMethod == "git" {
			if _, err := exec.LookPath("git"); err != nil {
				log.Printf("[executor] 'git' not found in PATH. Auto-installing git package...")
				if pkgErr := InstallSystemPackages([]manifest.SystemPackage{{Name: "git", Apt: "git", Dnf: "git"}}); pkgErr != nil {
					log.Printf("[executor] Auto-install git failed: %v", pkgErr)
				}
			}
		}

		err := RunDeployment(m, vars, selectedMethod)
		results = append(results, StepResult{
			Index:  len(results),
			Name:   fmt.Sprintf("Deployment (%s)", selectedMethod),
			Output: fmt.Sprintf("Deployed via %s", selectedMethod),
			Error:  err,
		})
		if err != nil {
			log.Printf("[executor] Stage 3/6 (Deploy) failed after %v: %v", time.Since(deployStart), err)
			return results, fmt.Errorf("deployment failed: %w", err)
		}
		// Ensure the app directory and all deployed files are owned by the restricted app user
		appPath := vars["APP_PATH"]
		if appPath != "" {
			shell.ExecuteCommand(fmt.Sprintf("chown -R panel_apps:www-data %s", shell.EscapeShellArg(appPath)))
		}
		log.Printf("[executor] Stage 3/6 (Deploy: %s) completed in %v", selectedMethod, time.Since(deployStart))
	}

	// 4. Pre-Install Hook
	if m.Hooks.PreInstall != "" {
		hookStart := time.Now()
		out, err := ExecWithSubstitute(m.Hooks.PreInstall, vars)
		results = append(results, StepResult{Name: "Pre-install Hook", Output: out, Error: err})
		if err != nil {
			log.Printf("[executor] Stage 4/6 (Pre-Install Hook) failed after %v: %v", time.Since(hookStart), err)
			return results, err
		}
		log.Printf("[executor] Stage 4/6 (Pre-Install Hook) completed in %v", time.Since(hookStart))
	}

	// 5. Install Steps
	if len(m.Install) > 0 {
		stepsStart := time.Now()
		for i, step := range m.Install {
			stepStart := time.Now()
			out, err := ExecStep(m, step, vars)
			results = append(results, StepResult{Index: i, Name: step.Name, Output: out, Error: err})
			if err != nil {
				log.Printf("[executor] Stage 5/6 (Step %d/%d: %s) failed after %v: %v", i+1, len(m.Install), step.Name, time.Since(stepStart), err)
				return results, fmt.Errorf("step '%s' failed: %w", step.Name, err)
			}
			log.Printf("[executor] Stage 5/6 (Step %d/%d: %s) completed in %v", i+1, len(m.Install), step.Name, time.Since(stepStart))
		}
		log.Printf("[executor] Stage 5/6 (All Steps) completed in %v", time.Since(stepsStart))
	}

	// 6. Post-Install Hook
	if m.Hooks.PostInstall != "" {
		hookStart := time.Now()
		out, err := ExecWithSubstitute(m.Hooks.PostInstall, vars)
		results = append(results, StepResult{Name: "Post-install Hook", Output: out, Error: err})
		if err != nil {
			log.Printf("[executor] Stage 6/6 (Post-Install Hook) failed after %v: %v", time.Since(hookStart), err)
			return results, err
		}
		log.Printf("[executor] Stage 6/6 (Post-Install Hook) completed in %v", time.Since(hookStart))
	}

	log.Printf("[executor] App %s installed successfully in %v", appName, time.Since(installStart))
	return results, nil
}

// RunCommand executes a specific command from the manifest's commands block.
func RunCommand(m *manifest.Manifest, cmdKey string, vars map[string]string) (string, error) {
	cmd, exists := m.Commands[cmdKey]
	if !exists {
		return "", fmt.Errorf("command '%s' not found in manifest", cmdKey)
	}

	return ExecStep(m, cmd.AsStep(), vars)
}

// ─────────────────────────────────────────
// UPDATE & DELETE FLOWS
// ─────────────────────────────────────────

// RunUpdate executes the update lifecycle defined in the manifest.
func RunUpdate(m *manifest.Manifest, vars map[string]string) ([]StepResult, error) {
	var results []StepResult

	if m.Hooks.PreUpdate != "" {
		out, err := ExecWithSubstitute(m.Hooks.PreUpdate, vars)
		results = append(results, StepResult{Name: "Pre-update Hook", Output: out, Error: err})
		if err != nil {
			return results, err
		}
	}

	var updateErr error
	for i, step := range m.Update {
		out, err := ExecStep(m, step, vars)
		results = append(results, StepResult{Index: i, Name: step.Name, Output: out, Error: err})
		if err != nil {
			updateErr = fmt.Errorf("update step '%s' failed: %w\n%s", step.Name, err, out)
			break
		}
	}

	// The hook also runs after a failed step: it undoes pre_update, which typically
	// puts the site into maintenance mode.
	if m.Hooks.PostUpdate != "" {
		out, err := ExecWithSubstitute(m.Hooks.PostUpdate, vars)
		results = append(results, StepResult{Name: "Post-update Hook", Output: out, Error: err})
		if err != nil {
			updateErr = errors.Join(updateErr, fmt.Errorf("post_update hook failed: %w\n%s", err, out))
		}
	}

	return results, updateErr
}

// RunDelete executes the deletion hooks and removes files if specified.
func RunDelete(m *manifest.Manifest, vars map[string]string) error {
	// 1. Run Pre-Delete Hook (e.g., stopping a custom daemon)
	if m.Delete.PreDelete != "" {
		_, err := ExecWithSubstitute(m.Delete.PreDelete, vars)
		if err != nil {
			return fmt.Errorf("pre_delete hook failed: %w", err)
		}
	}

	// 2. Remove files via shell if requested
	if m.Delete.RemoveFiles {
		appPath := vars["APP_PATH"]
		if appPath != "" && appPath != "/" { // Safety check
			res := shell.ExecuteCommand(fmt.Sprintf("rm -rf %s", shell.EscapeShellArg(appPath)))
			if res.Error != nil {
				return fmt.Errorf("failed to remove files: %w", res.Error)
			}
		}
	}

	// Note: DropDatabase and RemoveWebserverConfig are handled by the Go handler,
	// because DeployBerry tracks these in its own SQLite DB and configs.
	return nil
}

// ─────────────────────────────────────────
// SYSTEM PACKAGE MANAGER (Cross-Platform)
// ─────────────────────────────────────────

// InstallSystemPackages detects the OS package manager and installs required dependencies.
func InstallSystemPackages(packages []manifest.SystemPackage) error {
	if len(packages) == 0 {
		return nil
	}

	pkgManager, installCmd := detectPackageManager()
	if pkgManager == "" {
		return fmt.Errorf("no supported package manager found (apt/dnf)")
	}

	var toInstall []string
	for _, pkg := range packages {
		// Resolve the correct package name for the detected OS
		name := pkg.ResolveForOS(pkgManager)
		if name != "" {
			toInstall = append(toInstall, name)
		}
	}

	if len(toInstall) == 0 {
		return nil
	}

	startTime := time.Now()

	// Example: apt-get install -y libvips-dev
	fullCmd := fmt.Sprintf("%s %s", installCmd, strings.Join(toInstall, " "))
	res := shell.ExecuteCommand(fullCmd)
	if res.Error != nil {
		log.Printf("[executor] Installing packages [%s] failed after %v: %v", strings.Join(toInstall, ", "), time.Since(startTime), res.Error)
		return fmt.Errorf("failed to install packages [%s]: %v\nOutput: %s", strings.Join(toInstall, ", "), res.Error, res.Output)
	}

	log.Printf("[executor] Installed packages [%s] in %v", strings.Join(toInstall, ", "), time.Since(startTime))

	// If redis-server or redis was in the installed package list, try to enable and start it
	for _, pkgName := range toInstall {
		if pkgName == "redis-server" || pkgName == "redis" {
			shell.ExecuteCommand("systemctl enable redis-server && systemctl start redis-server || service redis-server start || systemctl enable redis && systemctl start redis || service redis start")
		}
	}

	return nil
}

func detectPackageManager() (string, string) {
	if _, err := exec.LookPath("apt-get"); err == nil {
		return "apt", "DEBIAN_FRONTEND=noninteractive apt-get -y -o Dpkg::Options::=\"--force-confdef\" -o Dpkg::Options::=\"--force-confold\" install"
	}
	if _, err := exec.LookPath("dnf"); err == nil {
		return "dnf", "dnf install -y"
	}
	return "", ""
}

// ─────────────────────────────────────────
// TOOL ACQUISITION
// ─────────────────────────────────────────

// AcquireTools checks for required binaries and fetches them if missing.
func AcquireTools(tools []manifest.Tool) error {
	for _, tool := range tools {
		// 1. Check if it's already installed via the Verify command
		if tool.Verify != "" {
			if res := shell.ExecuteCommand(tool.Verify); res.Error == nil {
				continue // Tool is already present and working
			}
		} else {
			// Fallback: just check if the binary exists in PATH
			if _, err := exec.LookPath(tool.Name); err == nil {
				continue
			}
		}

		// 2. Not found, we need to install it based on the method provided
		var installCmd string
		switch {
		case tool.Url != "":
			dest := tool.Dest
			if dest == "" {
				dest = "/usr/local/bin/" + tool.Name
			}
			installCmd = fmt.Sprintf("curl -fsSL %s -o %s && chmod +x %s", tool.Url, dest, dest)
		case tool.Npm != "":
			installCmd = fmt.Sprintf("npm install -g %s", tool.Npm)
		case tool.Pip != "":
			installCmd = fmt.Sprintf("pip3 install %s || pip3 install --break-system-packages %s", tool.Pip, tool.Pip)
		case tool.Composer != "":
			installCmd = fmt.Sprintf("composer global require %s", tool.Composer)
		case tool.Run != "":
			installCmd = tool.Run
		default:
			// If tool is missing and no acquisition method was provided
			return fmt.Errorf("tool '%s' is missing and no acquisition method was provided in the manifest", tool.Name)
		}

		log.Printf("[executor] Installing tool '%s'...", tool.Name)
		startTime := time.Now()
		res := shell.ExecuteCommand(installCmd)
		if res.Error != nil {
			log.Printf("[executor] Tool '%s' installation failed after %v: %v", tool.Name, time.Since(startTime), res.Error)
			return fmt.Errorf("failed to acquire tool '%s': %v\nOutput: %s", tool.Name, res.Error, res.Output)
		}
		log.Printf("[executor] Tool '%s' installed in %v", tool.Name, time.Since(startTime))
	}
	return nil
}

// ─────────────────────────────────────────
// UTILITIES
// ─────────────────────────────────────────

// ExecWithSubstitute handles variable substitution and runs the shell command.
func ExecWithSubstitute(cmdStr string, vars map[string]string) (string, error) {
	cmdStr = shell.SubstituteVars(cmdStr, vars)
	res := shell.ExecuteAsAppUser(cmdStr, vars["APP_PATH"])
	if res.Error != nil {
		return res.Output, res.Error
	}
	return res.Output, nil
}

// ExecStep executes a manifest Step which can have a Run script, a WebProxy action, a RestartProcess flag, or an oxmgr action.
func ExecStep(m *manifest.Manifest, step manifest.Step, vars map[string]string) (string, error) {
	// Check everything before running anything, so that a bad domain does not leave half a site behind.
	if step.IsEmpty() {
		return "", fmt.Errorf("step '%s' has no action", step.Name)
	}
	if step.CreateWebProxy != nil {
		if _, err := webProxyDomain(step.CreateWebProxy.Domain, vars); err != nil {
			return "", fmt.Errorf("create_webproxy: %w", err)
		}
	}
	if step.DeleteWebProxy != "" {
		if _, err := webProxyDomain(step.DeleteWebProxy, vars); err != nil {
			return "", fmt.Errorf("delete_webproxy: %w", err)
		}
	}

	var outputs []string

	// 1. Run shell script
	if step.Run != "" {
		out, err := ExecWithSubstitute(step.Run, vars)
		if out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), err
		}
	}

	// 2. Create Web Proxy
	if step.CreateWebProxy != nil {
		out, err := ExecuteCreateWebProxy(m, step.CreateWebProxy, vars)
		if out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), err
		}
	}

	// 3. Delete Web Proxy
	if step.DeleteWebProxy != "" {
		out, err := ExecuteDeleteWebProxy(m, step.DeleteWebProxy, vars)
		if out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), err
		}
	}

	// 4. Restart Process
	if step.RestartProcess {
		out, err := ExecuteRestartProcess(m, vars)
		if out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), err
		}
	}

	// 5. Process manager action
	if action := step.ProcessAction(); action != "" {
		out, err := ExecuteProcessAction(m, action, vars)
		if out != "" {
			outputs = append(outputs, out)
		}
		if err != nil {
			return strings.Join(outputs, "\n"), err
		}
	}

	return strings.Join(outputs, "\n"), nil
}

// webProxyDomain resolves and validates a domain. It ends up in webserver configs and in the
// paths of files that are written and removed as root.
func webProxyDomain(domain string, vars map[string]string) (string, error) {
	domain = strings.TrimSpace(shell.SubstituteVars(domain, vars))
	if !domainRegex.MatchString(domain) {
		return "", fmt.Errorf("invalid domain '%s'", domain)
	}
	return domain, nil
}

// ExecuteCreateWebProxy creates webserver vhosts (Nginx/Caddy) and registers a new domain/site proxy natively.
func ExecuteCreateWebProxy(m *manifest.Manifest, proxyCfg *manifest.WebProxyConfig, vars map[string]string) (string, error) {
	if proxyCfg == nil {
		return "", nil
	}

	domain, err := webProxyDomain(proxyCfg.Domain, vars)
	if err != nil {
		return "", fmt.Errorf("create_webproxy: %w", err)
	}

	appPath := vars["APP_PATH"]
	baseCfg := BuildWebConfig(m, appPath, domain, vars)

	if proxyCfg.ProxyTo != "" {
		baseCfg.ReverseProxyURL = shell.SubstituteVars(proxyCfg.ProxyTo, vars)
	}
	if proxyCfg.RootPath != "" {
		baseCfg.RootPath = shell.SubstituteVars(proxyCfg.RootPath, vars)
	}
	if proxyCfg.PHPVersion != "" {
		baseCfg.PHPVersion = shell.SubstituteVars(proxyCfg.PHPVersion, vars)
	}

	err = webservers.CreateWebConfigs(baseCfg)
	if webservers.IsCaddyUnavailable(err) {
		// The site is saved and published once Caddy runs, so the installation can go on
		return fmt.Sprintf("Saved web proxy for %s: %v", domain, err), nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to configure webserver for %s: %w", domain, err)
	}

	return fmt.Sprintf("Configured web proxy for %s (proxy: %s)", domain, baseCfg.ReverseProxyURL), nil
}

// ExecuteDeleteWebProxy drops webserver vhosts (Nginx/Caddy) for the specified domain.
func ExecuteDeleteWebProxy(m *manifest.Manifest, domainStr string, vars map[string]string) (string, error) {
	domain, err := webProxyDomain(domainStr, vars)
	if err != nil {
		return "", fmt.Errorf("delete_webproxy: %w", err)
	}

	webservers.DeleteWebConfigInternal(domain)
	return fmt.Sprintf("Removed web proxy configuration for %s", domain), nil
}

// processName returns the name an app's process is registered under.
func processName(m *manifest.Manifest, vars map[string]string) string {
	if m != nil && m.Process.Name != "" {
		return shell.SubstituteVars(m.Process.Name, vars)
	}
	return vars["APP_NAME"]
}

// processStartCommand returns the command that starts an app, or "" if the manifest has none.
func processStartCommand(m *manifest.Manifest, vars map[string]string) string {
	if m == nil {
		return ""
	}
	if startCmd := shell.SubstituteVars(m.Process.GetStartCommand(), vars); startCmd != "" {
		return startCmd
	}
	return vars["ENTRY_POINT"]
}

// ExecuteRestartProcess restarts the app's process, creating it if it is missing.
func ExecuteRestartProcess(m *manifest.Manifest, vars map[string]string) (string, error) {
	if m == nil {
		return "", fmt.Errorf("cannot restart process: manifest is nil")
	}
	return processes.RestartProcess(processName(m, vars), processStartCommand(m, vars), vars["APP_PATH"])
}

// ExecuteProcessAction runs a manifest action such as "restart {APP_NAME}". The process name is
// optional and defaults to the app's own process.
func ExecuteProcessAction(m *manifest.Manifest, actionStr string, vars map[string]string) (string, error) {
	action, target, _ := strings.Cut(strings.TrimSpace(shell.SubstituteVars(actionStr, vars)), " ")
	target = strings.Trim(strings.TrimSpace(target), `'"`)
	if target == "" {
		target = processName(m, vars)
	}

	switch action {
	case "restart":
		return processes.RestartProcess(target, processStartCommand(m, vars), vars["APP_PATH"])
	case "start":
		return processes.StartProcess(target, processStartCommand(m, vars), vars["APP_PATH"])
	case "stop":
		return processes.StopProcess(target)
	case "reload":
		return processes.ReloadProcess(target)
	case "remove", "delete":
		return processes.DeleteProcess(target)
	case "logs":
		return processes.ProcessLogs(target, vars["LINES"])
	case "info", "status":
		return processes.ProcessStatus(target)
	default:
		return "", fmt.Errorf("unsupported process action '%s'", action)
	}
}
