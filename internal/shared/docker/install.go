package docker

import (
	"fmt"
	"os/exec"

	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

// Installed reports whether the docker engine and its compose plugin are available.
func Installed() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	return exec.Command("docker", "compose", "version").Run() == nil
}

// Install installs Docker CE and the Docker Compose plugin with the system's package manager.
func Install() error {
	if Installed() {
		return nil
	}

	var installCmd string
	if _, err := exec.LookPath("apt-get"); err == nil {
		installCmd = "DEBIAN_FRONTEND=noninteractive apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io docker-compose-v2 || curl -fsSL https://get.docker.com | sh"
	} else if _, err := exec.LookPath("dnf"); err == nil {
		installCmd = "dnf install -y docker docker-compose-plugin || curl -fsSL https://get.docker.com | sh"
	} else {
		installCmd = "curl -fsSL https://get.docker.com | sh"
	}

	res := shell.ExecuteCommand(installCmd)
	if !res.Success {
		return fmt.Errorf("Failed to install Docker: %w", res.Error)
	}

	// Enable and start Docker service
	shell.ExecuteCommand("systemctl enable --now docker")

	return nil
}
