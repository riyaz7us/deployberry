package containerapps

import (
	"fmt"
	"os/exec"

	"github.com/riyaz7us/deployberry/internal/shared/shell"
)

// GetComposeCmd returns the compose command. Only the Compose v2 plugin is supported:
// the standalone docker-compose v1 reached end of life in 2023.
func GetComposeCmd() string {
	return "docker compose"
}

// IsDockerInstalled checks that the docker engine and its compose plugin are available
func IsDockerInstalled() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	return exec.Command("docker", "compose", "version").Run() == nil
}

// InstallDocker installs Docker CE and Docker Compose plugin using the detected system package manager
func InstallDocker() error {
	if IsDockerInstalled() {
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
		return fmt.Errorf("failed to install Docker: %v\nOutput: %s", res.Error, res.Output)
	}

	// Enable and start Docker service
	shell.ExecuteCommand("systemctl enable --now docker")

	return nil
}
