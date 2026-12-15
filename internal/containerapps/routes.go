package containerapps

import (
	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers the container app endpoints on the protected API group, and their live topics
func RegisterRoutes(r *gin.RouterGroup) {
	registerLiveTopics()

	registry := r.Group("/containerapps")
	{
		registry.GET("/registry", listRegistryHandler)
		registry.GET("/registry/:slug/requirements", getRequirementsHandler)
		registry.POST("/inspect-git", inspectGitHandler)
		registry.POST("/registry/:slug/install", installHandler)
		registry.POST("/registry/:slug/update", updateHandler)
		registry.POST("/registry/:slug/command", commandHandler)
		registry.DELETE("/registry/:slug/delete", deleteHandler)
	}

	// Installed apps, by ID
	apps := r.Group("/applications")
	{
		apps.GET("", listApplications)
		apps.GET("/:id", getApplication)
		apps.GET("/:id/status", getApplicationStatus)
		apps.GET("/:id/config", getApplicationConfig)
		apps.PUT("/:id/config", updateApplication)
		apps.PATCH("/:id/config", patchApplicationConfig)
		apps.PUT("/:id/domain", changeDomain)

		apps.POST("/:id/start", executeApplicationCommand("start"))
		apps.POST("/:id/stop", executeApplicationCommand("stop"))
		apps.POST("/:id/restart", executeApplicationCommand("restart"))
		apps.DELETE("/:id", deleteApplication)

		apps.POST("/:id/update", updateApplicationManifest)
		apps.POST("/:id/republish-webconfig", republishApplicationWebConfig)
		apps.POST("/:id/command", runApplicationCommand)
		apps.GET("/:id/logs", getApplicationLogs)
		apps.GET("/:id/logs/stream", streamApplicationLogs)
		apps.GET("/:id/files", listEditableFiles)
	}
}
