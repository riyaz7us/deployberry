package files

import (
	"net/http"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/files"

	"github.com/gin-gonic/gin"
)

// executeGitOperation handles various git operations for a given path
func executeGitOperation(c *gin.Context) {
	var op files.GitOperation
	if err := c.ShouldBindJSON(&op); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	var result files.GitResult

	switch op.Action {
	case "pull":
		result = files.GitPull(op)
	case "force_pull":
		result = files.GitForcePull(op)
	case "stash":
		result = files.GitStash(op)
	case "apply_stash":
		result = files.GitApplyStash(op)
	case "reset_hard":
		result = files.GitResetHard(op)
	case "status":
		result = files.GitStatusCmd(op)
	case "log":
		result = files.GitLog(op)
	case "fetch":
		result = files.GitFetch(op)
	case "branch":
		result = files.GitBranch(op)
	case "checkout":
		result = files.GitCheckout(op)
	default:
		errs.Fail(c, http.StatusBadRequest, "Unknown git action")
		return
	}

	if result.Success {
		c.JSON(http.StatusOK, result)
	} else {
		c.JSON(http.StatusInternalServerError, result)
	}
}

// getGitStatus returns comprehensive git status for a path
func getGitStatus(c *gin.Context) {
	path := c.Query("path")
	if path == "" {
		errs.Fail(c, http.StatusBadRequest, "Path is required")
		return
	}

	status, err := files.GetGitRepoStatus(path)
	if err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	c.JSON(http.StatusOK, status)
}

// getSSHKey handles SSH key retrieval and generation
func getSSHKey(c *gin.Context) {
	result := files.GetOrGenerateSSHKey()

	if result.Success {
		c.JSON(http.StatusOK, result)
	} else {
		c.JSON(http.StatusInternalServerError, result)
	}
}
