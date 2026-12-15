package proxy

import (
	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers the Caddy and site configuration endpoints on the protected API group
func RegisterRoutes(r *gin.RouterGroup) {
	caddy := r.Group("/caddy")
	{
		caddy.POST("/install", InstallCaddy)
		caddy.POST("/start", CaddyAction("start"))
		caddy.POST("/stop", CaddyAction("stop"))
		caddy.POST("/reload", CaddyAction("reload"))
		caddy.POST("/restart", CaddyAction("restart"))
		caddy.POST("/uninstall", CaddyAction("uninstall"))
		caddy.GET("/status", CaddyStatus)
	}

	webconfigs := r.Group("/webconfigs")
	{
		webconfigs.GET("", listSites)
		webconfigs.POST("", createSite)
		webconfigs.POST("/:domain/deploy", deploySite)
		webconfigs.POST("/:domain/recreate", deploySite)
		webconfigs.DELETE("/:domain", deleteSite)
	}
}
