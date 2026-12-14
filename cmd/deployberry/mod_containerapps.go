package main

import (
	"github.com/riyaz7us/deployberry/internal/containerapps"

	"github.com/gin-gonic/gin"
)

func init() {
	routeRegistries = append(routeRegistries, func(r *gin.Engine, api *gin.RouterGroup) {
		containerapps.RegisterRoutes(api)
	})
}
