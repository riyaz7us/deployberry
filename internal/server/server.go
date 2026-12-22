// Package server holds what every DeployBerry binary shares: startup checks, the HTTP engine,
// login and the authenticated /api group. Each binary in cmd/ adds its own routes to it.
package server

import (
	"context"
	"log"
	"net/http"
	"os"
	"runtime/debug"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/shell"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// New prepares the panel's data and returns the engine and its authenticated /api group.
// It exits when the process is not root or the panel's data cannot be opened.
func New() (*gin.Engine, *gin.RouterGroup) {
	debug.SetGCPercent(50)

	if !globals.IsDevelopment() {
		gin.SetMode(gin.ReleaseMode)
		if os.Getuid() != 0 {
			log.Fatal("This program must be run as root")
		}
	}

	if err := os.Chdir(globals.BASE_DIR); err != nil {
		log.Fatal("Failed to change to app directory: " + err.Error())
	}
	if err := shell.StartupCheck(); err != nil {
		log.Fatal("Startup Check Failed: " + err.Error())
	}

	r := gin.Default()
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Authorization", "Origin", "Content-Type"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Every binary requires a login: the API runs as root and can start any container.
	r.POST("/api/login", loginHandler)
	api := r.Group("/api")
	api.Use(authMiddleware())
	api.GET("/logged-in", loggedIn)
	api.GET("/version", versionHandler)
	api.GET("/stream", streamHandler)

	// Binaries that serve the UI replace this fallback
	r.NoRoute(func(c *gin.Context) {
		errs.Fail(c, http.StatusNotFound, "API route not found")
	})

	return r, api
}

// Run serves on PORT, or on :7717 when it is not set.
func Run(r *gin.Engine) {
	port := os.Getenv("PORT")
	if port == "" {
		port = ":7717"
	}
	go runLink(context.Background(), r)
	log.Fatal(r.Run(port))
}
