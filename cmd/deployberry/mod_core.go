//go:build !containerapps_only && linux

package main

import (
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/riyaz7us/deployberry/internal/core/applications"
	"github.com/riyaz7us/deployberry/internal/core/files"
	"github.com/riyaz7us/deployberry/internal/core/firewall"
	"github.com/riyaz7us/deployberry/internal/core/handlers"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
	"github.com/riyaz7us/deployberry/ui"

	"github.com/gin-gonic/gin"
)

func init() {
	routeRegistries = append(routeRegistries, func(r *gin.Engine, api *gin.RouterGroup) {
		// Protected core routes
		api.GET("stats", handlers.CheckResourceUsage)
		api.GET("/logged-in", handlers.LoggedIn)
		files.RegisterRoutes(api)
		applications.RegisterRoutes(api)
		webservers.RegisterRoutes(api)
		firewall.RegisterRoutes(api)

		// Static UI file server
		subFS, err := fs.Sub(ui.Assets, "dist")
		if err != nil {
			log.Fatal("Failed to load embedded web assets: ", err)
		}
		fileServer := http.FileServer(http.FS(subFS))

		r.NoRoute(func(c *gin.Context) {
			reqPath := c.Request.URL.Path
			if strings.HasPrefix(reqPath, "/api") {
				c.JSON(http.StatusNotFound, gin.H{"error": "API route not found"})
				return
			}

			cleanPath := strings.TrimPrefix(path.Clean(reqPath), "/")

			// 1. SSG/Nuxt route match (e.g. /login -> login/index.html)
			// This also perfectly handles the root "/" request (cleanPath="") -> "index.html"
			if data, err := fs.ReadFile(subFS, path.Join(cleanPath, "index.html")); err == nil {
				c.Data(http.StatusOK, "text/html; charset=utf-8", data)
				return
			}

			// 2. Exact file match for static assets (e.g. /_nuxt/app.js)
			if f, err := subFS.Open(cleanPath); err == nil && cleanPath != "" {
				f.Close()
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}

			// 3. SPA dynamic route fallback (serve root index.html)
			data, _ := fs.ReadFile(subFS, "index.html")
			c.Data(http.StatusOK, "text/html; charset=utf-8", data)
		})
	})
}
