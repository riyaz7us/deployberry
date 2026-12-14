// Package native adds native apps (language runtimes, system databases, oxmgr processes, the
// native installer and cron) to the panel. It exists only on the legacy/native branch and is
// an add-on to master: cmd/deployberry calls Init and RegisterRoutes, and native apps are
// managed through master's /applications API by setting containerapps.OtherApps.
package native

import (
	"log"

	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/native/appinstaller"
	"github.com/riyaz7us/deployberry/internal/native/cronjobs"
	"github.com/riyaz7us/deployberry/internal/native/cronmanager"
	"github.com/riyaz7us/deployberry/internal/native/databases"
	"github.com/riyaz7us/deployberry/internal/native/languages"
	"github.com/riyaz7us/deployberry/internal/native/models"
	"github.com/riyaz7us/deployberry/internal/native/processes"

	"github.com/gin-gonic/gin"
)

// Init migrates the native tables, loads the cron jobs and takes over non-Docker apps.
// Call it after server.New, which opens the panel database.
func Init() {
	if err := models.Migrate(); err != nil {
		log.Fatalf("Failed to migrate native tables: %v", err)
	}
	if err := cronjobs.LoadCrons(); err != nil {
		log.Printf("Warning: Failed to load cron jobs: %v", err)
	}
	containerapps.OtherApps = nativeApps{}
}

// RegisterRoutes adds the native endpoints to the authenticated API group.
func RegisterRoutes(api *gin.RouterGroup) {
	cronmanager.RegisterRoutes(api)
	processes.RegisterRoutes(api)
	languages.RegisterRoutes(api)
	databases.RegisterRoutes(api)
	appinstaller.RegisterRoutes(api)
}
