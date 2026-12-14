package main

import (
	"github.com/riyaz7us/deployberry/internal/core/handlers"
	"github.com/riyaz7us/deployberry/internal/core/middleware"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

var routeRegistries []func(r *gin.Engine, api *gin.RouterGroup)

func main() {
	// Tune GC percent threshold
	debug.SetGCPercent(50)

	// Disable Gin logging/debug statements in production
	if !globals.IsDevelopment() {
		gin.SetMode(gin.ReleaseMode)
	}

	if len(os.Args) > 1 {
		command := os.Args[1]
		if !globals.IsDevelopment() && os.Getuid() != 0 {
			log.Fatal("This program must be run as root")
		}
		if command == "install-caddy" {
			fmt.Println("Installing Caddy...")
			if _, err := webservers.InstallCaddy(); err != nil {
				log.Fatalf("Failed to install caddy: %v", err)
			}
			fmt.Println("Caddy installed successfully.")
			return
		}
		shell.HandleCommand(command)
		return
	}

	if err := os.Chdir(globals.BASE_DIR); err != nil {
		log.Fatal("Failed to change to app directory: " + err.Error())
	}
	if err := shell.StartupCheck(); err != nil {
		log.Fatal("Startup Check Failed: " + err.Error())
	}

	if !globals.IsDevelopment() && os.Getuid() != 0 {
		log.Fatal("This program must be run as root")
	}

	r := gin.Default()

	// CORS Middleware
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Authorization", "Origin", "Content-Type"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Every build requires a login: the API runs as root and can start any container.
	r.POST("/api/login", handlers.Login)
	api := r.Group("/api")
	api.Use(middleware.AuthMiddleware())

	// Builds with a UI replace this fallback
	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": "API route not found"})
	})

	// Register routes from compiled modules
	for _, reg := range routeRegistries {
		reg(r, api)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = ":7717"
	}
	log.Fatal(r.Run(port))
}
