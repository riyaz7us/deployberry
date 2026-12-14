package webservers

import (
	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers the Caddy and site configuration endpoints on the protected API group
func RegisterRoutes(r *gin.RouterGroup) {
	caddy := r.Group("/caddy")
	{
		caddy.POST("/install", InstallCaddyHandler)
		caddy.POST("/start", CaddyActionHandler("start"))
		caddy.POST("/stop", CaddyActionHandler("stop"))
		caddy.POST("/reload", CaddyActionHandler("reload"))
		caddy.POST("/restart", CaddyActionHandler("restart"))
		caddy.POST("/uninstall", CaddyActionHandler("uninstall"))
		caddy.GET("/status", GetCaddyStatus)
	}

	webconfigs := r.Group("/webconfigs")
	{
		webconfigs.GET("", WebConfigList)
		webconfigs.POST("", WebConfigCreate)
		webconfigs.POST("/:domain/deploy", WebConfigDeploy)
		webconfigs.POST("/:domain/recreate", WebConfigDeploy)
		webconfigs.DELETE("/:domain", WebConfigDelete)
	}
}
