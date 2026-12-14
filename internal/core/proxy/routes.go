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
		webconfigs.GET("", ListSites)
		webconfigs.POST("", CreateSite)
		webconfigs.POST("/:domain/deploy", DeploySite)
		webconfigs.POST("/:domain/recreate", DeploySite)
		webconfigs.DELETE("/:domain", DeleteSite)
	}
}
