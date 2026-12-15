package server

import (
	"net/http"

	"github.com/riyaz7us/deployberry/internal/shared/version"

	"github.com/gin-gonic/gin"
)

// versionHandler answers GET /api/version: the build's version and the API features it supports.
func versionHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "version": version.Version, "features": version.Features})
}
