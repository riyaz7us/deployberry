// Package core holds the panel's own features: file manager, firewall, Caddy and server stats.
// The orchestrator agent does not include them.
package core

import (
	"github.com/riyaz7us/deployberry/internal/core/files"
	"github.com/riyaz7us/deployberry/internal/core/firewall"
	"github.com/riyaz7us/deployberry/internal/core/proxy"
	"github.com/riyaz7us/deployberry/internal/core/sysinfo"
	"github.com/riyaz7us/deployberry/internal/shared/live"

	"github.com/gin-gonic/gin"
)

// RegisterRoutes adds the panel features to the authenticated API group, and the server's resource
// usage to the live stream.
func RegisterRoutes(api *gin.RouterGroup) {
	live.Register("server", func(string) (live.Source, error) { return sysinfo.Watch, nil })
	files.RegisterRoutes(api)
	firewall.RegisterRoutes(api)
	proxy.RegisterRoutes(api)
}
