package processes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/shell"

	"github.com/gin-gonic/gin"
)

// The release is pinned and checksum-verified because it is installed as root.
// To upgrade, change the version and both checksums (from the release's SHA256SUMS).
const (
	oxmgrVersion      = "v0.7.0"
	oxmgrSHA256X86_64 = "8cf8558409b0ae303b515b448b4306a310ba372e09fd8ce69c3745f2185bf608"
	oxmgrSHA256ARM64  = "e44dc90e224a97e52cbf8ae3376086798106b9f543f9befc0afaf5348aaa1c0d"

	oxmgrServiceName = "deployberry-oxmgr"
	oxmgrServicePath = "/etc/systemd/system/" + oxmgrServiceName + ".service"

	defaultLogLines = 100
)

var (
	errOxmgrMissing    = errors.New("oxmgr is not installed")
	errProcessNotFound = errors.New("process not found in oxmgr")

	oxmgrNamePattern   = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	oxmgrInvalidChars  = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
	nodeScriptPattern  = regexp.MustCompile(`^[^\s'"=;&|]+\.(js|cjs|mjs)(\s|$)`)
	oxmgrInstallerLock sync.Mutex
)

// buildStartCommand returns the script followed by its arguments, each escaped for bash.
func (c ProcessConfig) buildStartCommand() string {
	parts := append([]string{strings.TrimSpace(c.Script)}, shell.EscapeShellArgs(c.Args)...)
	return strings.Join(parts, " ")
}

// oxmgrProcess is the part of `oxmgr list --json` that the panel uses.
type oxmgrProcess struct {
	ID            uint64   `json:"id"`
	Name          string   `json:"name"`
	Command       string   `json:"command"`
	Args          []string `json:"args,omitempty"`
	Cwd           string   `json:"cwd"`
	PID           *uint32  `json:"pid"`
	Status        string   `json:"status"`
	RestartCount  uint32   `json:"restart_count"`
	CPUPercent    float64  `json:"cpu_percent"`
	MemoryBytes   uint64   `json:"memory_bytes"`
	LastStartedAt *uint64  `json:"last_started_at"`
	LastError     *string  `json:"last_error"`
}

// ─────────────────────────────────────────
// COMMAND AND NAME HELPERS
// ─────────────────────────────────────────

// oxmgrName maps an app name to a valid oxmgr name. Oxmgr only accepts letters, digits,
// '-' and '_', and reserves "all". Changed names get a hash suffix so that
// "My App" and "My-App" stay two different processes.
func oxmgrName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || (name != "all" && oxmgrNamePattern.MatchString(name)) {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	base := strings.Trim(oxmgrInvalidChars.ReplaceAllString(name, "-"), "-")
	if base == "" {
		base = "app"
	}
	return base + "-" + hex.EncodeToString(sum[:3])
}

// envPrefix loads the runtime paths (nvm, pyenv, ...) into every managed process, because
// the oxmgr daemon is started by systemd without them.
func envPrefix() string {
	return "source " + globals.ENV_PATH + " 2>/dev/null; "
}

// wrapCommand turns a shell command into an oxmgr command line. Oxmgr executes programs
// directly, so bash is needed for pipes, quoting and environment loading.
func wrapCommand(startCmd string) string {
	startCmd = strings.TrimSpace(startCmd)
	// PM2 ran "server.js" with node implicitly; existing manifests rely on that.
	if nodeScriptPattern.MatchString(startCmd) {
		startCmd = "node " + startCmd
	}
	return "bash -c " + shell.EscapeShellArg(envPrefix()+startCmd)
}

// displayCommand is the inverse of wrapCommand, for showing a process to the user.
func displayCommand(p oxmgrProcess) string {
	if p.Command == "bash" && len(p.Args) == 2 && p.Args[0] == "-c" {
		return strings.TrimPrefix(p.Args[1], envPrefix())
	}
	return strings.Join(append([]string{p.Command}, p.Args...), " ")
}

func parseProcessList(output string) ([]oxmgrProcess, error) {
	processes := []oxmgrProcess{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &processes); err != nil {
		return nil, fmt.Errorf("unexpected output from oxmgr list: %w", err)
	}
	return processes, nil
}

// ─────────────────────────────────────────
// OXMGR CLI
// ─────────────────────────────────────────

// runOxmgr runs an oxmgr subcommand as the app user.
func runOxmgr(args ...string) (string, error) {
	if !oxmgrInstalled() {
		return "", errOxmgrMissing
	}
	res := shell.ExecuteAsAppUser("oxmgr "+strings.Join(shell.EscapeShellArgs(args), " "), "")
	if !res.Success {
		return res.Output, fmt.Errorf("oxmgr %s failed: %w", args[0], res.Error)
	}
	return res.Output, nil
}

func listProcesses() ([]oxmgrProcess, error) {
	out, err := runOxmgr("list", "--json")
	if err != nil {
		return nil, err
	}
	return parseProcessList(out)
}

// findProcess looks a process up by its exact name. Every single-process action goes through
// it, because oxmgr itself also resolves a numeric name such as "3" as a process ID.
func findProcess(name string) (*oxmgrProcess, error) {
	target := oxmgrName(name)
	if target == "" {
		return nil, errors.New("process name is required")
	}
	processes, err := listProcesses()
	if err != nil {
		return nil, err
	}
	for i := range processes {
		if processes[i].Name == target {
			return &processes[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errProcessNotFound, name)
}

func runOnProcess(name string, action string, extraArgs ...string) (string, error) {
	proc, err := findProcess(name)
	if err != nil {
		return "", err
	}
	return runOxmgr(append([]string{action, proc.Name}, extraArgs...)...)
}

// CreateProcess registers and starts a new process. It fails if the name is already taken.
func CreateProcess(name, startCmd, appPath string) (string, error) {
	target := oxmgrName(name)
	if target == "" {
		return "", errors.New("process name is required")
	}
	if strings.TrimSpace(startCmd) == "" {
		return "", fmt.Errorf("no start command defined for process '%s'", name)
	}
	if err := EnsureOxmgrInstalled(); err != nil {
		return "", err
	}
	args := []string{"start", wrapCommand(startCmd), "--name", target, "--restart", "always"}
	if appPath != "" {
		args = append(args, "--cwd", appPath)
	}
	return runOxmgr(args...)
}

// StartProcess starts an existing process, or creates it from startCmd if oxmgr does not know it.
func StartProcess(name, startCmd, appPath string) (string, error) {
	proc, err := findProcess(name)
	switch {
	case err == nil:
		if proc.Status == "running" {
			return fmt.Sprintf("Process '%s' is already running", name), nil
		}
		// `oxmgr start` only creates processes; a stopped one is started with restart.
		return runOxmgr("restart", proc.Name)
	case errors.Is(err, errProcessNotFound), errors.Is(err, errOxmgrMissing):
		if strings.TrimSpace(startCmd) == "" {
			return "", err
		}
		// An app installed before the switch may still run under PM2 and hold the port.
		RemoveLegacyPm2Process(name)
		return CreateProcess(name, startCmd, appPath)
	default:
		return "", err
	}
}

// RestartProcess restarts a process, or creates it from fallbackStartCmd if it is missing.
func RestartProcess(name, fallbackStartCmd, appPath string) (string, error) {
	out, err := runOnProcess(name, "restart")
	if errors.Is(err, errProcessNotFound) || errors.Is(err, errOxmgrMissing) {
		return StartProcess(name, fallbackStartCmd, appPath)
	}
	return out, err
}

// StopProcess stops a process and keeps it registered.
func StopProcess(name string) (string, error) {
	return runOnProcess(name, "stop")
}

// DeleteProcess stops a process and removes it from oxmgr.
func DeleteProcess(name string) (string, error) {
	return runOnProcess(name, "delete")
}

// ReloadProcess replaces a running process with minimal downtime.
func ReloadProcess(name string) (string, error) {
	return runOnProcess(name, "reload")
}

// ProcessStatus returns oxmgr's detailed status text for a process.
func ProcessStatus(name string) (string, error) {
	return runOnProcess(name, "status")
}

// ProcessLogs returns the last lines of a process's output. Invalid line counts use the default.
func ProcessLogs(name, lines string) (string, error) {
	count, err := strconv.Atoi(lines)
	if err != nil || count <= 0 {
		count = defaultLogLines
	}
	return runOnProcess(name, "logs", "--lines", strconv.Itoa(count))
}

// CleanupProcess removes an app's process from oxmgr and from PM2, which managed older installs.
func CleanupProcess(name string) error {
	RemoveLegacyPm2Process(name)
	_, err := DeleteProcess(name)
	if errors.Is(err, errProcessNotFound) || errors.Is(err, errOxmgrMissing) {
		return nil
	}
	return err
}

// RemoveLegacyPm2Process deletes a process from PM2 if the app user has a PM2 daemon.
func RemoveLegacyPm2Process(name string) {
	if strings.TrimSpace(name) == "" || name == "all" {
		return // "all" would delete every PM2 process
	}
	shell.ExecuteAsAppUser(fmt.Sprintf(
		`if [ -f "$HOME/.pm2/pm2.pid" ] && command -v pm2 >/dev/null; then pm2 delete %s && pm2 save --force; fi`,
		shell.EscapeShellArg(name)), "")
}

// ─────────────────────────────────────────
// INSTALLATION
// ─────────────────────────────────────────

func oxmgrInstalled() bool {
	return shell.ExecuteCommand("command -v oxmgr").Success
}

// EnsureOxmgrInstalled installs the oxmgr binary and its systemd service when they are missing.
func EnsureOxmgrInstalled() error {
	oxmgrInstallerLock.Lock()
	defer oxmgrInstallerLock.Unlock()

	// Without its user the service would only restart in a loop.
	if !shell.ExecuteCommand("id -u panel_apps").Success {
		return errors.New("the system user 'panel_apps' is missing: run the DeployBerry installer, or 'make dev-setup' in development")
	}

	if !oxmgrInstalled() {
		if res := shell.ExecuteCommand(oxmgrInstallScript()); !res.Success {
			return fmt.Errorf("failed to install oxmgr: %s", res.Output)
		}
	}
	return ensureOxmgrService()
}

func oxmgrInstallScript() string {
	return fmt.Sprintf(`set -e
case "$(uname -m)" in
    x86_64|amd64) ARCH=x86_64; SUM=%s ;;
    aarch64|arm64) ARCH=aarch64; SUM=%s ;;
    *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
curl -fsSL --connect-timeout 15 --retry 3 "https://github.com/Vladimir-Urik/OxMgr/releases/download/%s/oxmgr-%s-$ARCH-unknown-linux-musl.tar.gz" -o "$TMP/oxmgr.tar.gz"
echo "$SUM  $TMP/oxmgr.tar.gz" | sha256sum -c - >/dev/null
tar -xzf "$TMP/oxmgr.tar.gz" -C "$TMP" oxmgr
install -m 0755 "$TMP/oxmgr" /usr/local/bin/oxmgr
`, oxmgrSHA256X86_64, oxmgrSHA256ARM64, oxmgrVersion, oxmgrVersion)
}

func oxmgrServiceUnit(binary string) string {
	return fmt.Sprintf(`[Unit]
Description=Oxmgr daemon for DeployBerry applications
After=network.target

[Service]
Type=simple
User=panel_apps
WorkingDirectory=~
ExecStart=%s daemon run
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
`, binary)
}

// stopSpawnedDaemonScript stops a daemon that the CLI spawned, so that the service can take over
// its port and processes. The daemon must get SIGTERM: `oxmgr daemon stop` marks every process as
// stopped, and the service would not bring them back. Its process groups are stopped as well,
// because the next daemon does not recognise them and would start second copies.
func stopSpawnedDaemonScript(user string) string {
	return fmt.Sprintf(`for daemon in $(pgrep -u %s -f '^[^ ]*oxmgr daemon run$'); do
    children=$(pgrep -P "$daemon")
    kill -TERM "$daemon"
    for child in $children; do kill -TERM -- "-$child"; done
    sleep 2
    for child in $children; do kill -KILL -- "-$child" 2>/dev/null; done
done
true`, user)
}

// ensureOxmgrService runs the daemon as its own service. Otherwise the CLI would spawn it inside
// deployberry.service, where a panel restart kills every app and nothing starts them at boot.
func ensureOxmgrService() error {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return nil // no systemd: the CLI starts the daemon on demand
	}
	res := shell.ExecuteCommand("command -v oxmgr")
	if !res.Success {
		return errOxmgrMissing
	}

	if _, err := os.Stat(oxmgrServicePath); os.IsNotExist(err) {
		if err := os.WriteFile(oxmgrServicePath, []byte(oxmgrServiceUnit(res.Output)), 0644); err != nil {
			return fmt.Errorf("failed to write oxmgr service: %w", err)
		}
	} else if shell.IsServiceActive(oxmgrServiceName) {
		return nil
	}

	shell.ExecuteCommand(stopSpawnedDaemonScript("panel_apps"))
	start := shell.ExecuteCommand("systemctl daemon-reload && systemctl enable --now " + oxmgrServiceName)
	if !start.Success {
		return fmt.Errorf("failed to start oxmgr service: %s", start.Output)
	}
	return nil
}

// ─────────────────────────────────────────
// GIN API ROUTE HANDLERS
// ─────────────────────────────────────────

func respond(c *gin.Context, output string, err error) {
	if err != nil {
		status := 500
		if errors.Is(err, errProcessNotFound) {
			status = 404
		}
		c.JSON(status, gin.H{"success": false, "error": err.Error(), "output": output})
		return
	}
	c.JSON(200, gin.H{"success": true, "output": output})
}

func OxmgrInstalled(c *gin.Context) {
	out, err := runOxmgr("--version")
	if err != nil {
		c.JSON(200, gin.H{"success": false, "error": err.Error(), "output": out})
		return
	}
	c.JSON(200, gin.H{"success": true, "version": strings.TrimSpace(out)})
}

func OxmgrInstall(c *gin.Context) {
	respond(c, "", EnsureOxmgrInstalled())
}

func OxmgrList(c *gin.Context) {
	processes, err := listProcesses()
	if err != nil {
		respond(c, "", err)
		return
	}
	for i := range processes {
		processes[i].Command = displayCommand(processes[i])
		processes[i].Args = nil
	}
	c.JSON(200, processes)
}

// OxmgrStartAll starts every process that is not running; oxmgr has no such command itself.
func OxmgrStartAll(c *gin.Context) {
	processes, err := listProcesses()
	if err != nil {
		respond(c, "", err)
		return
	}
	var outputs []string
	var failures []error
	for _, p := range processes {
		if p.Status == "running" || p.Status == "restarting" || p.Status == "scheduled" {
			continue
		}
		out, err := runOxmgr("restart", p.Name)
		outputs = append(outputs, out)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", p.Name, err))
		}
	}
	respond(c, strings.Join(outputs, "\n"), errors.Join(failures...))
}

func OxmgrStopAll(c *gin.Context) {
	out, err := runOxmgr("stop", "all")
	respond(c, out, err)
}

func OxmgrRestartAll(c *gin.Context) {
	out, err := runOxmgr("restart", "all")
	respond(c, out, err)
}

// processHandler binds the request body and runs an action on it.
func processHandler(action func(ProcessConfig) (string, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var config ProcessConfig
		if err := c.ShouldBindJSON(&config); err != nil {
			c.JSON(400, gin.H{"success": false, "error": err.Error()})
			return
		}
		out, err := action(config)
		respond(c, out, err)
	}
}

var (
	OxmgrProcessCreate = processHandler(func(p ProcessConfig) (string, error) {
		return CreateProcess(p.Name, p.buildStartCommand(), "")
	})
	OxmgrProcessStart = processHandler(func(p ProcessConfig) (string, error) {
		return StartProcess(p.Name, "", "")
	})
	OxmgrProcessStop = processHandler(func(p ProcessConfig) (string, error) {
		return StopProcess(p.Name)
	})
	OxmgrProcessRestart = processHandler(func(p ProcessConfig) (string, error) {
		return runOnProcess(p.Name, "restart")
	})
	OxmgrProcessDelete = processHandler(func(p ProcessConfig) (string, error) {
		return DeleteProcess(p.Name)
	})
)

func OxmgrLogs(c *gin.Context) {
	out, err := ProcessLogs(c.Param("name"), c.Query("lines"))
	respond(c, out, err)
}
