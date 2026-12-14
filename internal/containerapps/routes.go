package containerapps

import (
	"github.com/gin-gonic/gin"
)

// RegisterRoutes registers the container app endpoints on the protected API group
func RegisterRoutes(r *gin.RouterGroup) {
	registry := r.Group("/containerapps")
	{
		registry.GET("/registry", ListRegistryHandler)
		registry.GET("/registry/:slug/requirements", GetRequirementsHandler)
		registry.POST("/inspect-git", InspectGitHandler)
		registry.POST("/registry/:slug/install", InstallHandler)
		registry.POST("/registry/:slug/update", UpdateHandler)
		registry.POST("/registry/:slug/command", CommandHandler)
		registry.DELETE("/registry/:slug/delete", DeleteHandler)
	}

	// Installed apps, by ID
	apps := r.Group("/applications")
	{
		apps.GET("", ListApplications)
		apps.GET("/status/stream", StreamApplicationStatuses)
		apps.GET("/:id", GetApplication)
		apps.GET("/:id/status", GetApplicationStatus)
		apps.GET("/:id/config", GetApplicationConfig)
		apps.PUT("/:id/config", UpdateApplication)

		apps.POST("/:id/start", ExecuteApplicationCommand("start"))
		apps.POST("/:id/stop", ExecuteApplicationCommand("stop"))
		apps.POST("/:id/restart", ExecuteApplicationCommand("restart"))
		apps.DELETE("/:id", DeleteApplication)

		apps.POST("/:id/update", UpdateApplicationManifest)
		apps.POST("/:id/republish-webconfig", RepublishApplicationWebConfig)
		apps.POST("/:id/command", RunApplicationCommand)
		apps.GET("/:id/logs", GetApplicationLogs)
		apps.GET("/:id/files", ListEditableFiles)
	}
}
