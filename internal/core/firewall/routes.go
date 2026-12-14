package firewall

import "github.com/gin-gonic/gin"

// RegisterRoutes attaches firewall endpoints to the protected API router group
func RegisterRoutes(r *gin.RouterGroup) {
	fw := r.Group("/firewall")
	{
		fw.GET("/status", GetStatus)
		fw.POST("/enable", Enable)
		fw.POST("/disable", Disable)
		fw.GET("/rules", ListRules)
		fw.POST("/rule/add", AddRule)
		fw.POST("/rule/delete", DeleteRule)
	}
}
