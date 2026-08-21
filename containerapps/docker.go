package containerapps

import (
	"fmt"
	"os/exec"
	"sync"

	"shared/shell"
)

var (
	detectedComposeCmd string
	composeCmdOnce     sync.Once
)

// GetComposeCmd returns the available compose command ("docker compose" or "docker-compose")
func GetComposeCmd() string {
	composeCmdOnce.Do(func() {
		res := shell.ExecuteCommand("docker compose version")
		if res.Success {
			detectedComposeCmd = "docker compose"
			return
		}
		res = shell.ExecuteCommand("docker-compose version")
		if res.Success {
			detectedComposeCmd = "docker-compose"
			return
		}
		detectedComposeCmd = "docker compose"
	})
	return detectedComposeCmd
}

// IsDockerInstalled checks if both docker engine and compose are available in PATH
func IsDockerInstalled() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	composeCmd := GetComposeCmd()
	res := shell.ExecuteCommand(fmt.Sprintf("%s version", composeCmd))
	return res.Success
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

	// Reset cached compose command lookup after fresh installation
	composeCmdOnce = sync.Once{}
	detectedComposeCmd = ""

	return nil
}
