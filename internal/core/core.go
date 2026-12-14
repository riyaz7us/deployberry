// Package core holds the panel's own features: file manager, firewall, Caddy and server stats.
// The orchestrator agent does not include them.
package core

import (
	"github.com/riyaz7us/deployberry/internal/core/files"
	"github.com/riyaz7us/deployberry/internal/core/firewall"
	"github.com/riyaz7us/deployberry/internal/core/proxy"
	"github.com/riyaz7us/deployberry/internal/core/stats"

	"github.com/gin-gonic/gin"
)

// RegisterRoutes adds the panel features to the authenticated API group.
func RegisterRoutes(api *gin.RouterGroup) {
	api.GET("/stats", stats.CheckResourceUsage)
	files.RegisterRoutes(api)
	firewall.RegisterRoutes(api)
	proxy.RegisterRoutes(api)
}
