package containerapps

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/files"

	"github.com/gin-gonic/gin"
)

var (
	composeCandidates    = []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"}
	dockerfileCandidates = []string{"Dockerfile", "dockerfile", "Dockerfile.prod"}
	envCandidates        = []string{".env.example", ".env.sample", ".env.template", ".env.defaults", "example.env", ".env"}
)

type InspectGitRequest struct {
	GitRepo   string `json:"gitRepo" binding:"required"`
	GitBranch string `json:"gitBranch"`
}

// findFirstFile finds the first matching candidate file in dir and returns its filename and content
func findFirstFile(dir string, candidates []string) (string, string, bool) {
	for _, candidate := range candidates {
		target := filepath.Join(dir, candidate)
		if content, err := os.ReadFile(target); err == nil {
			return candidate, string(content), true
		}
	}
	return "", "", false
}

// hasAnyFile checks if any of the candidate files exist in dir
func hasAnyFile(dir string, candidates []string) bool {
	for _, candidate := range candidates {
		target := filepath.Join(dir, candidate)
		if _, err := os.Stat(target); err == nil {
			return true
		}
	}
	return false
}

// InspectGitHandler inspects a remote repository shallowly to detect compose or dockerfile
func InspectGitHandler(c *gin.Context) {
	var req InspectGitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	req.GitRepo = strings.TrimSpace(req.GitRepo)
	if req.GitRepo == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Git repository URL is required"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	tempDir, cleanup, err := files.GitCloneTemp(ctx, req.GitRepo, req.GitBranch)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": fmt.Sprintf("Failed to clone git repository: %v", err)})
		return
	}
	defer cleanup()

	composePath, composeFile, hasCompose := findFirstFile(tempDir, composeCandidates)
	hasDockerfile := hasAnyFile(tempDir, dockerfileCandidates)
	_, envExample, _ := findFirstFile(tempDir, envCandidates)

	buildType := "none"
	if hasCompose && hasDockerfile {
		buildType = "both"
	} else if hasCompose {
		buildType = "compose"
	} else if hasDockerfile {
		buildType = "dockerfile"
	}

	var detectedProfiles []string
	detectedPort := 80
	var portInUse bool

	if hasCompose {
		parsed := InspectCompose(composeFile)
		detectedProfiles = parsed.Profiles
		if parsed.DetectedPort > 0 {
			detectedPort = parsed.DetectedPort
		}
		portInUse = !IsPortAvailable(detectedPort)
	}

	c.JSON(http.StatusOK, gin.H{
		"success":          true,
		"buildType":        buildType,
		"composeFile":      composeFile,
		"composePath":      composePath,
		"hasCompose":       hasCompose,
		"hasDockerfile":    hasDockerfile,
		"detectedPort":     detectedPort,
		"portInUse":        portInUse,
		"envExample":       envExample,
		"detectedProfiles": detectedProfiles,
	})
}
