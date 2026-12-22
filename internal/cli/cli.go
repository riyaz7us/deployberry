package cli

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// Run executes a CLI command such as "install", "register" or "register-agent".
func Run(command string) {
	if !globals.IsDevelopment() && os.Getuid() != 0 {
		log.Fatal("This program must be run as root")
	}

	switch command {
	case "install-caddy":
		runInstallCaddy()
	case "install":
		runInstall()
	case "uninstall":
		runUninstall()
	case "start", "stop", "restart":
		runServiceCmd(command)
	case "status":
		runStatus()
	case "logs":
		runLogs()
	case "exec":
		runExec()
	case "register":
		runRegister()
	case "register-agent", "register_agent":
		runRegisterAgent()
	case "revoke-agent", "revoke_agent":
		runRevokeAgent()
	default:
		fmt.Printf("Unknown command: %s\n", command)
		fmt.Println("Available commands: install, install-caddy, uninstall, start, stop, restart, status, logs, exec, register, register-agent, revoke-agent")
	}
}

// Internal CLI Helpers

func requireRoot() {
	if !globals.IsDevelopment() && os.Getuid() != 0 {
		log.Fatal("Error: This operation must be run as root (sudo)")
	}
}

func promptInput(prompt string) string {
	fmt.Print(prompt)
	reader := bufio.NewReader(os.Stdin)
	text, _ := reader.ReadString('\n')
	return strings.TrimSpace(text)
}

func promptConfirm(prompt string) bool {
	ans := promptInput(prompt + " [y/N]: ")
	return strings.EqualFold(ans, "y") || strings.EqualFold(ans, "yes")
}

func runInteractiveCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func runRegister() {
	var username, password string

	if len(os.Args) >= 4 {
		username = os.Args[2]
		password = os.Args[3]
	} else {
		username = promptInput("Enter username: ")
		password = promptInput("Enter password: ")
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		fmt.Println("Error hashing password:", err)
		return
	}

	db := repository.GetDB()
	var existingUser repository.User
	if err := db.Where("username = ?", username).First(&existingUser).Error; err == nil {
		existingUser.Password = string(hashedPassword)
		if err := db.Save(&existingUser).Error; err != nil {
			fmt.Println("Error updating user password:", err)
			return
		}
		fmt.Printf("Updated password for user: %s\nPassword update successful!\n", username)
	} else {
		if err := db.Create(&repository.User{Username: username, Password: string(hashedPassword)}).Error; err != nil {
			fmt.Println("Error registering user:", err)
			return
		}
		fmt.Printf("Registering user: %s\nRegistration successful!\n", username)
	}

	var users []repository.User
	if err := db.Find(&users).Error; err != nil {
		fmt.Println("Error getting users:", err)
	} else {
		fmt.Println("in database:")
		for _, user := range users {
			fmt.Printf("Following users are registered: %s\n", user.Username)
		}
	}
}

type AgentRegistrationPayload struct {
	TempKey     string `json:"temp_key"`
	AgentToken  string `json:"agent_token"`
	Hostname    string `json:"hostname"`
	WhitelistIP string `json:"whitelist_ip,omitempty"`
}

func runRegisterAgent() {
	fs := flag.NewFlagSet("register-agent", flag.ContinueOnError)
	hookEndpoint := fs.String("hook-endpoint", os.Getenv("DEPLOYBERRY_HOOK_ENDPOINT"), "Orchestrator webhook endpoint URL")
	tempKey := fs.String("temp-key", os.Getenv("DEPLOYBERRY_TEMP_KEY"), "Temporary registration key")
	whitelistIP := fs.String("whitelist-ip", os.Getenv("DEPLOYBERRY_WHITELIST_IP"), "IP address to whitelist")

	_ = fs.Parse(os.Args[2:])

	if *hookEndpoint == "" || *tempKey == "" {
		fmt.Println("Error: --hook-endpoint and --temp-key are required for agent registration.")
		fmt.Println("Usage:")
		fmt.Println("  sudo deployberry register-agent --hook-endpoint=<URL> --temp-key=<KEY> [--whitelist-ip=<IP>]")
		fmt.Println("  or set environment variables: DEPLOYBERRY_HOOK_ENDPOINT, DEPLOYBERRY_TEMP_KEY, DEPLOYBERRY_WHITELIST_IP")
		return
	}

	fmt.Println("======================================")
	fmt.Println("DeployBerry Agent Registration")
	fmt.Println("======================================")
	fmt.Printf("Orchestrator Endpoint: %s\n", *hookEndpoint)

	if err := repository.InitDatabase(); err != nil {
		fmt.Println("Error initializing database:", err)
		return
	}
	jwtSecret := shell.GetJWTSecret()

	db := repository.GetDB()
	var user repository.User
	if err := db.Where("username = ?", "orchestrator").First(&user).Error; err != nil {
		randomBytes := make([]byte, 16)
		_, _ = rand.Read(randomBytes)
		hashedPassword, _ := bcrypt.GenerateFromPassword(randomBytes, bcrypt.DefaultCost)
		if err := db.Create(&repository.User{Username: "orchestrator", Password: string(hashedPassword)}).Error; err != nil {
			fmt.Println("Warning: Failed to create orchestrator user in database:", err)
		}
	}

	issuedAt := time.Now().Unix()
	claims := jwt.MapClaims{
		"username": "orchestrator",
		"role":     "agent",
		"exp":      time.Now().AddDate(10, 0, 0).Unix(),
		"iat":      issuedAt,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	agentToken, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		fmt.Println("Error signing agent JWT token:", err)
		return
	}

	hostname, _ := os.Hostname()

	payload := AgentRegistrationPayload{
		TempKey:     *tempKey,
		AgentToken:  agentToken,
		Hostname:    hostname,
		WhitelistIP: *whitelistIP,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		fmt.Println("Error encoding registration payload:", err)
		return
	}

	fmt.Println("Connecting to orchestrator webhook...")
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest("POST", *hookEndpoint, bytes.NewBuffer(payloadBytes))
	if err != nil {
		fmt.Println("Error creating HTTP request:", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "DeployBerry-Agent/1.0")

	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("Error calling orchestrator endpoint:", err)
		return
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		fmt.Println("✅ Successfully registered with orchestrator!")
		repository.SetConfig(db, "orchestrator_connected", "true")
		repository.SetConfig(db, "hook_endpoint", *hookEndpoint)
		saveLink(db, respBody, agentToken)
		// Only now that the orchestrator holds the new token are the earlier ones cancelled
		repository.SetConfig(db, repository.AgentTokensSinceKey, strconv.FormatInt(issuedAt, 10))
		if *whitelistIP != "" {
			repository.SetConfig(db, "whitelist_ip", *whitelistIP)
			fmt.Printf("Whitelisted Orchestrator IP: %s\n", *whitelistIP)
		}
	} else {
		fmt.Printf("❌ Orchestrator registration failed (HTTP %d): %s\n", resp.StatusCode, string(respBody))
	}
}

// runRevokeAgent cancels every orchestrator token, so that no orchestrator can control this server
// until register-agent is run again.
func runRevokeAgent() {
	if err := repository.InitDatabase(); err != nil {
		fmt.Println("Error initializing database:", err)
		return
	}
	db := repository.GetDB()
	// A second ahead, so that a token issued in this same second is cancelled too
	since := strconv.FormatInt(time.Now().Unix()+1, 10)
	if err := repository.SetConfig(db, repository.AgentTokensSinceKey, since); err != nil {
		fmt.Println("Error revoking the agent token:", err)
		return
	}
	db.Where("key IN ?", []string{"link_url", "link_token"}).Delete(&repository.Config{})
	fmt.Println("The orchestrator's token is revoked. Restarting the service to close its connection.")
	runServiceCmd("restart")
}

// saveLink stores where the service should dial the orchestrator, when the orchestrator offers a link.
func saveLink(db *gorm.DB, response []byte, agentToken string) {
	var reply struct {
		LinkURL string `json:"link_url"`
	}
	_ = json.Unmarshal(response, &reply)
	if reply.LinkURL == "" {
		db.Where("key IN ?", []string{"link_url", "link_token"}).Delete(&repository.Config{})
		return
	}
	repository.SetConfig(db, "link_token", agentToken)
	repository.SetConfig(db, "link_url", reply.LinkURL)
	fmt.Println("The service will connect to the orchestrator at", reply.LinkURL)
}

func runInstall() {
	requireRoot()

	fmt.Println("======================================")
	fmt.Println("DeployBerry Installer")
	fmt.Println("======================================")
	fmt.Println()

	fmt.Println("Setting up system user and group...")
	if err := exec.Command("getent", "group", "www-data").Run(); err != nil {
		if err := exec.Command("groupadd", "-r", "www-data").Run(); err != nil {
			log.Printf("Warning: Failed to create group www-data: %v", err)
		}
	}

	if err := exec.Command("id", "-u", "panel_apps").Run(); err != nil {
		cmd := exec.Command("useradd", "--system", "--create-home", "--home-dir", "/home/panel_apps", "--shell", "/bin/bash", "-G", "www-data", "panel_apps")
		if err := cmd.Run(); err != nil {
			log.Fatalf("Error: Failed to create system user panel_apps: %v", err)
		}
	} else {
		_ = exec.Command("usermod", "-s", "/bin/bash", "panel_apps").Run()
	}

	fmt.Println("Creating directories...")
	dirs := []string{
		"/opt/deployberry/bin",
		"/opt/deployberry/scripts",
		"/opt/deployberry/web",
		"/var/lib/deployberry/webconfigs",
		"/var/lib/deployberry/tools",
		"/var/lib/deployberry/data",
		"/var/lib/deployberry/backups",
		"/var/log/deployberry",
		"/etc/deployberry",
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0755); err != nil {
			log.Fatalf("Error: Failed to create directory %s: %v", d, err)
		}
	}
	// These hold passwords and everything the apps know
	for _, d := range []string{"/var/lib/deployberry/data", "/var/lib/deployberry/backups"} {
		if err := os.Chmod(d, 0700); err != nil {
			log.Fatalf("Error: Failed to protect directory %s: %v", d, err)
		}
	}

	fmt.Println("Installing DeployBerry executable...")
	selfPath, err := os.Executable()
	if err != nil {
		log.Fatalf("Error: Failed to get path of current executable: %v", err)
	}

	targetBin := "/opt/deployberry/bin/deployberry"
	if err := copyFile(selfPath, targetBin); err != nil {
		log.Fatalf("Error: Failed to copy executable to %s: %v", targetBin, err)
	}
	if err := os.Chmod(targetBin, 0755); err != nil {
		log.Fatalf("Error: Failed to make executable: %v", err)
	}

	fmt.Println("Creating command line symlink...")
	symlinkPath := "/usr/local/bin/deployberry"
	_ = os.Remove(symlinkPath)
	if err := os.Symlink(targetBin, symlinkPath); err != nil {
		log.Printf("Warning: Failed to create symlink: %v. You can link manually with: ln -s %s %s", err, targetBin, symlinkPath)
	}

	symlinkPanel17Path := "/usr/local/bin/panel17"
	_ = os.Remove(symlinkPanel17Path)
	_ = os.Symlink(targetBin, symlinkPanel17Path)

	fmt.Println("Configuring environment...")
	envFile := "/etc/deployberry/env.sh"
	envContent := `#!/bin/bash
export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
`
	if err := os.WriteFile(envFile, []byte(envContent), 0644); err != nil {
		log.Printf("Warning: Failed to write environment file %s: %v", envFile, err)
	}

	wireBashrc("/home/panel_apps/.bashrc", "source /etc/deployberry/env.sh 2>/dev/null", "panel_apps", "panel_apps")
	wireBashrc("/root/.bashrc", "source /etc/deployberry/env.sh 2>/dev/null", "root", "root")

	fmt.Println("Creating systemd service...")
	serviceFile := "/etc/systemd/system/deployberry.service"
	serviceContent := `[Unit]
Description=DeployBerry Control Panel
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=/opt/deployberry
ExecStart=/opt/deployberry/bin/deployberry
Restart=on-failure
NoNewPrivileges=false
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
`
	if err := os.WriteFile(serviceFile, []byte(serviceContent), 0644); err != nil {
		log.Fatalf("Error: Failed to write systemd service file: %v", err)
	}

	fmt.Println("Activating DeployBerry service...")
	_ = exec.Command("systemctl", "daemon-reload").Run()
	_ = exec.Command("systemctl", "enable", "deployberry").Run()

	if shell.IsServiceActive("deployberry") {
		fmt.Println("Restarting active DeployBerry service...")
		_ = exec.Command("systemctl", "restart", "deployberry").Run()
	} else {
		fmt.Println("Starting DeployBerry service...")
		_ = exec.Command("systemctl", "start", "deployberry").Run()
	}

	fmt.Println()
	fmt.Println("======================================")
	fmt.Println("Installation Complete!")
	fmt.Println("======================================")
	fmt.Println()
	fmt.Println("DeployBerry has been installed successfully.")
	fmt.Println()
	fmt.Println("Next steps:")
	fmt.Println("  1. Register an admin user: deployberry register <username> <password>")
	fmt.Println("  2. Access panel: http://your-server-ip:7717")
	fmt.Println()
}

func runUninstall() {
	requireRoot()

	fmt.Println("======================================")
	fmt.Println("DeployBerry Uninstaller")
	fmt.Println("======================================")
	fmt.Println()
	fmt.Println("This will completely remove DeployBerry from your system.")
	fmt.Println("The following will be removed:")
	fmt.Println("  - /opt/deployberry/ (application files)")
	fmt.Println("  - /etc/systemd/system/deployberry.service (systemd service)")
	fmt.Println("  - /usr/local/bin/deployberry (CLI symlink)")
	fmt.Println("  - /etc/deployberry/ (configuration)")
	fmt.Println("  - /var/log/deployberry/ (logs)")
	fmt.Println()

	if !promptConfirm("Are you sure you want to continue?") {
		fmt.Println("Uninstallation cancelled.")
		return
	}

	fmt.Println("Stopping DeployBerry service...")
	_ = exec.Command("systemctl", "stop", "deployberry").Run()
	_ = exec.Command("systemctl", "disable", "deployberry").Run()

	fmt.Println("Removing systemd service...")
	_ = os.Remove("/etc/systemd/system/deployberry.service")
	_ = exec.Command("systemctl", "daemon-reload").Run()

	fmt.Println("Removing CLI symlinks...")
	_ = os.Remove("/usr/local/bin/deployberry")
	_ = os.Remove("/usr/local/bin/panel17")

	fmt.Println("Removing application files...")
	_ = os.RemoveAll("/opt/deployberry")

	if promptConfirm("Remove data directory /var/lib/deployberry?") {
		fmt.Println("Removing data directory...")
		_ = os.RemoveAll("/var/lib/deployberry")
	} else {
		fmt.Println("Data directory preserved.")
	}

	fmt.Println("Removing log files...")
	_ = os.RemoveAll("/var/log/deployberry")

	fmt.Println("Removing environment files...")
	_ = os.RemoveAll("/etc/deployberry")

	fmt.Println()
	fmt.Println("======================================")
	fmt.Println("Uninstallation Complete!")
	fmt.Println("======================================")
	fmt.Println()
}

func runServiceCmd(action string) {
	if err := runInteractiveCmd("sudo", "systemctl", action, "deployberry"); err != nil {
		log.Fatalf("Error running systemctl %s deployberry: %v", action, err)
	}
}

func runStatus() {
	_ = runInteractiveCmd("systemctl", "status", "deployberry")
}

func runLogs() {
	_ = runInteractiveCmd("journalctl", "-u", "deployberry", "-f")
}

func runExec() {
	if len(os.Args) < 3 {
		log.Fatalf("Usage: deployberry exec <command> [args...]")
	}
	args := os.Args[2:]
	pwd, err := os.Getwd()
	if err != nil {
		pwd = "/"
	}

	escapedPwd := shell.EscapeShellArg(pwd)
	cmdString := fmt.Sprintf("source %s 2>/dev/null && { cd %s 2>/dev/null || { echo \"Warning: Working directory is not accessible. Falling back to home directory.\" >&2; cd ~panel_apps 2>/dev/null || cd /; }; } && exec %s",
		globals.ENV_PATH, escapedPwd, strings.Join(shell.EscapeShellArgs(args), " "))

	if err := runInteractiveCmd("sudo", "-u", "panel_apps", "-H", "bash", "-c", cmdString); err != nil {
		os.Exit(1)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return errs.Wrapf(err, "Failed to open %s", src)
	}
	defer in.Close()

	// Write to a temporary file in the same directory first for atomicity
	dir := filepath.Dir(dst)
	tempFile, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return errs.Wrapf(err, "Failed to create a temporary file in %s", dir)
	}
	tempName := tempFile.Name()

	// Clean up temp file on failure
	defer os.Remove(tempName)

	if _, err = io.Copy(tempFile, in); err != nil {
		tempFile.Close()
		return errs.Wrapf(err, "Failed to copy %s", src)
	}

	// Sync to ensure data is written to disk
	if err := tempFile.Sync(); err != nil {
		tempFile.Close()
		return errs.Wrap(err, "Failed to write the copy to disk")
	}
	tempFile.Close()

	// Ensure correct permissions (matching the original 0755)
	if err := os.Chmod(tempName, 0755); err != nil {
		return errs.Wrap(err, "Failed to set the permissions of the copy")
	}

	// Atomically replace the old file with the new one
	return errs.Wrapf(os.Rename(tempName, dst), "Failed to replace %s", dst)
}

func wireBashrc(filePath, sourceCmd, owner, group string) {
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		_ = os.WriteFile(filePath, []byte(""), 0644)
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		return
	}

	if !strings.Contains(string(content), sourceCmd) {
		f, err := os.OpenFile(filePath, os.O_APPEND|os.O_WRONLY, 0644)
		if err == nil {
			_, _ = f.WriteString("\n" + sourceCmd + "\n")
			_ = f.Close()
		}
	}

	if owner != "root" {
		_ = exec.Command("chown", owner+":"+group, filePath).Run()
	}
}

func runInstallCaddy() {
	fmt.Println("Installing Caddy...")
	if _, err := webservers.InstallCaddy(); err != nil {
		log.Fatalf("Failed to install caddy: %v", err)
	}
	fmt.Println("Caddy installed successfully.")
}
