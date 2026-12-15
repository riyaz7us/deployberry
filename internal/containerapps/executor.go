package containerapps

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/files"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

// composeStartupDelay gives freshly started containers time to initialize internal services
var composeStartupDelay = 5 * time.Second

// StepResult tracks the output and status of each executed command
type StepResult struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Output string `json:"output"`
	Error  string `json:"error,omitempty"`
}

// IsPortAvailable verifies that a host port is valid, not reserved by proxy, not in DB, and not listening
func IsPortAvailable(port int) bool {
	if port <= 0 || port == 80 || port == 443 {
		return false
	}

	// 1. Check Deployberry database records
	var count int64
	repository.GetDB().Model(&repository.ContainerApp{}).Where("host_port = ?", port).Count(&count)
	if count > 0 {
		return false
	}

	// 2. Check actual host TCP socket
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return false
	}
	_ = l.Close()

	return true
}

// GetFreePort finds an available TCP port on the host in the range 9000-10000
func GetFreePort() (int, error) {
	for port := 9000; port <= 10000; port++ {
		if IsPortAvailable(port) {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free ports available in range 9000-10000")
}

// envFileContent returns the .env file of vars, as writeEnvFile writes it.
func envFileContent(vars map[string]string) string {
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, k := range keys {
		v := vars[k]
		if strings.Contains(v, "\n") || strings.Contains(v, " ") || strings.Contains(v, "\"") {
			v = fmt.Sprintf("%q", v)
		}
		b.WriteString(fmt.Sprintf("%s=%s\n", k, v))
	}
	return b.String()
}

func writeEnvFile(appPath string, vars map[string]string) error {
	envPath := filepath.Join(appPath, ".env")
	if err := os.WriteFile(envPath, []byte(envFileContent(vars)), 0600); err != nil {
		return errs.Wrap(err, "Failed to write the .env file")
	}
	// WriteFile keeps the mode of an existing file, such as an .env from a Git repository
	if err := os.Chmod(envPath, 0600); err != nil {
		return errs.Wrap(err, "Failed to protect the .env file")
	}
	return nil
}

// SanitizeComposeContent removes explicit container_name directives to prevent cross-app container name collisions
func SanitizeComposeContent(content string) string {
	var cleanLines []string
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "container_name:") {
			continue
		}
		cleanLines = append(cleanLines, line)
	}
	return strings.Join(cleanLines, "\n")
}

// writeComposeStack substitutes variables and writes docker-compose.yml and .env. The app's port
// listens on 127.0.0.1 only when it has a domain (see bindPorts).
func writeComposeStack(appPath string, composeContent string, vars map[string]string) error {
	composeContent = SanitizeComposeContent(shell.SubstituteVars(composeContent, vars))
	composeContent = bindPorts(composeContent, vars["HOST_PORT"], vars["DOMAIN"] != "")
	composePath := filepath.Join(appPath, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte(composeContent), 0644); err != nil {
		return errs.Wrap(err, "Failed to write docker-compose.yml")
	}

	return writeEnvFile(appPath, vars)
}

// runCompose runs a compose action on the app's stack and returns its output. Its error is the
// command's stderr. Tests replace it.
var runCompose = func(appPath string, action string) (string, error) {
	cmd := fmt.Sprintf("cd %s && %s %s", shell.EscapeShellArg(appPath), GetComposeCmd(), action)
	res := shell.ExecuteCommand(cmd)
	return res.Output, res.Error
}

// ExecuteInContainer executes a command inside the primary container of the compose stack
func ExecuteInContainer(appPath string, serviceName string, command string) shell.BashResult {
	composeCmd := GetComposeCmd()
	cmdStr := fmt.Sprintf("cd %s && %s exec -T %s sh -c %s",
		shell.EscapeShellArg(appPath),
		composeCmd,
		shell.EscapeShellArg(serviceName),
		shell.EscapeShellArg(command),
	)
	return shell.ExecuteCommand(cmdStr)
}

// RunSourceDeployment fetches the application source code into the APP_PATH before building the container
func RunSourceDeployment(vars map[string]string) error {
	appPath := vars["APP_PATH"]
	if err := os.MkdirAll(appPath, 0755); err != nil {
		return errs.Wrap(err, "Failed to create the app directory")
	}

	method := vars["DEPLOYMENT_METHOD"]
	if method != "git" {
		return fmt.Errorf("unsupported deployment method: %s", method)
	}

	branch := vars["GIT_BRANCH"]

	// If it's already a cloned git repository, pull latest changes
	if _, err := os.Stat(filepath.Join(appPath, ".git")); err == nil {
		return pullSource(appPath, branch)
	}

	source := vars["GIT_REPO"]
	if source == "" {
		return fmt.Errorf("git repository URL not configured")
	}

	return files.GitClone(files.GitCloneOptions{
		Repo:      source,
		Branch:    branch,
		TargetDir: appPath,
		Depth:     1,
	})
}

// pullSource updates a cloned repository. The panel's docker-compose.yml and .env may replace files
// of the same name in the repository, which would make git refuse to pull. They are put back to the
// committed version for the pull; afterwards the caller writes them again. If the pull fails, the
// panel's versions are restored, because the running app still needs them.
func pullSource(appPath, branch string) error {
	generated := make(map[string][]byte)
	restore := func() error {
		for name, content := range generated {
			path := filepath.Join(appPath, name)
			_ = os.Remove(path) // a new file gets the strict mode, not the one from the repository
			if err := os.WriteFile(path, content, 0600); err != nil {
				return errs.Wrapf(err, "Failed to restore %s", name)
			}
		}
		return nil
	}

	for _, name := range []string{"docker-compose.yml", ".env"} {
		if _, err := files.ExecGit(appPath, "ls-files", "--error-unmatch", "--", name); err != nil {
			continue // not part of the repository
		}
		content, err := os.ReadFile(filepath.Join(appPath, name))
		if err != nil {
			return errors.Join(errs.Wrapf(err, "Failed to read %s", name), restore())
		}
		generated[name] = content
		if _, err := files.ExecGit(appPath, "checkout", "HEAD", "--", name); err != nil {
			return errors.Join(fmt.Errorf("Failed to reset %s: %w", name, err), restore())
		}
	}

	if result := files.GitPull(files.GitOperation{Path: appPath, Branch: branch}); !result.Success {
		return errors.Join(errs.Newf("Git pull failed: %s", result.Error), restore())
	}
	return nil
}

// executeSteps runs a series of step definitions on the host or inside a container service
func executeSteps(steps []manifest.Step, vars map[string]string, appPath string, defaultService string, phaseName string) ([]StepResult, error) {
	results := []StepResult{}
	for i, step := range steps {
		stepRunSubbed := shell.SubstituteVars(step.Run, vars)
		var output string
		var err error

		if step.RunOnHost {
			res := shell.ExecuteCommand(stepRunSubbed)
			output = res.Output
			if !res.Success {
				err = fmt.Errorf("The %s step '%s' failed on the host: %w", phaseName, step.Name, res.Error)
			}
		} else {
			targetService := defaultService
			if step.Service != "" {
				targetService = step.Service
			}
			res := ExecuteInContainer(appPath, targetService, stepRunSubbed)
			output = res.Output
			if !res.Success {
				err = fmt.Errorf("The %s step '%s' failed inside the container service '%s': %w", phaseName, step.Name, targetService, res.Error)
			}
		}

		var errMsg string
		if err != nil {
			errMsg = err.Error()
		}
		results = append(results, StepResult{
			Index:  i,
			Name:   step.Name,
			Output: output,
			Error:  errMsg,
		})
		if err != nil {
			return results, err
		}
	}
	return results, nil
}

// RunLifecycle fetches sources if configured, syncs the compose stack, and runs the phase steps.
// When update is true the stack is recreated with fresh images and update steps are executed.
func RunLifecycle(m *manifest.Manifest, composeContent string, vars map[string]string, containerName string, update bool) ([]StepResult, error) {
	appPath := vars["APP_PATH"]

	// 1. Fetch source repository if configured
	if vars["DEPLOYMENT_METHOD"] == "git" {
		if err := RunSourceDeployment(vars); err != nil {
			return nil, fmt.Errorf("Failed to fetch the app's source code: %w", err)
		}
	}

	// 2. Write docker-compose.yml/.env and bring the stack up
	action := "up -d --build"
	if update {
		// Recreate the containers in place. After a "down", compose would no longer find their
		// unnamed volumes, and apps that keep data in those would start empty.
		action = fmt.Sprintf("pull && %s up -d --build --force-recreate", GetComposeCmd())
	}
	if err := writeComposeStack(appPath, composeContent, vars); err != nil {
		return nil, err
	}
	if !update {
		// Only before the containers start: their data folders may be inside the app's folder, and
		// a database stops working when its files change owner.
		setAppOwnership(appPath)
	}
	if _, err := runCompose(appPath, action); err != nil {
		return nil, fmt.Errorf("Failed to start the containers: %w", err)
	}

	// Allow containers to initialize their internal services before running steps
	time.Sleep(composeStartupDelay)

	// 3. Run phase steps
	steps, phase := m.Install, "install"
	if update {
		steps, phase = m.Update, "update"
	}
	return executeSteps(steps, vars, appPath, containerName, phase)
}

// RunDelete shuts down compose services and removes their volumes and the application directory.
// With keepData, volumes and files stay. It fails if the containers could not be removed.
func RunDelete(appPath string, keepData bool) error {
	// Without a compose file (failed install) or without docker there is nothing to shut down.
	_, statErr := os.Stat(filepath.Join(appPath, "docker-compose.yml"))
	_, dockerErr := exec.LookPath("docker")
	if statErr == nil && dockerErr == nil {
		cmd := fmt.Sprintf("cd %s && %s down", shell.EscapeShellArg(appPath), GetComposeCmd())
		if !keepData {
			cmd += " -v"
		}
		if res := shell.ExecuteCommand(cmd); !res.Success {
			return fmt.Errorf("Failed to remove the containers: %w", res.Error)
		}
	}

	if !keepData && appPath != "" && appPath != "/" {
		if err := os.RemoveAll(appPath); err != nil {
			return errs.Wrap(err, "Failed to remove the app directory")
		}
	}
	return nil
}
