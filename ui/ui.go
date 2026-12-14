// Package ui embeds the generated Nuxt app (ui/dist) and serves it.
package ui

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed all:dist
var Assets embed.FS

// Serve answers every request that matched no route with the UI; unknown /api paths still get a JSON 404.
func Serve(r *gin.Engine) {
	subFS, err := fs.Sub(Assets, "dist")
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

		// 1. Prerendered route (e.g. /login -> login/index.html); "/" gives index.html
		if data, err := fs.ReadFile(subFS, path.Join(cleanPath, "index.html")); err == nil {
			c.Data(http.StatusOK, "text/html; charset=utf-8", data)
			return
		}

		// 2. Static asset (e.g. /_nuxt/app.js)
		if f, err := subFS.Open(cleanPath); err == nil && cleanPath != "" {
			f.Close()
			fileServer.ServeHTTP(c.Writer, c.Request)
			return
		}

		// 3. Client-side route: the SPA's index.html
		data, _ := fs.ReadFile(subFS, "index.html")
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
}
