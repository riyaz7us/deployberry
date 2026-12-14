package firewall

import (
	"net/http"
	"github.com/riyaz7us/deployberry/internal/shared/firewall"
	"strings"

	"github.com/gin-gonic/gin"
)

// Helper functions for standardized JSON responses
func respondError(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{
		"success": false,
		"error":   msg,
	})
}

func respondOK(c *gin.Context, data gin.H) {
	data["success"] = true
	c.JSON(http.StatusOK, data)
}

// GetStatus returns the active firewall status
func GetStatus(c *gin.Context) {
	status, err := firewall.GetStatus()
	if err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}

	respondOK(c, gin.H{
		"active":      status.Active,
		"engine":      status.Engine,
		"rules_count": status.RulesCount,
	})
}

// Enable activates the firewall engine with optional initial allowed ports
func Enable(c *gin.Context) {
	var req struct {
		Ports []string `json:"ports"`
	}
	_ = c.ShouldBindJSON(&req)

	if err := firewall.Enable(req.Ports...); err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}

	respondOK(c, gin.H{"message": "Firewall enabled successfully"})
}

// Disable deactivates the firewall engine
func Disable(c *gin.Context) {
	if err := firewall.Disable(); err != nil {
		respondError(c, http.StatusInternalServerError, err.Error())
		return
	}

	respondOK(c, gin.H{"message": "Firewall disabled successfully"})
}

// ListRules lists all active firewall rules
func ListRules(c *gin.Context) {
	rules, err := firewall.ListRules()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   err.Error(),
			"rules":   []firewall.Rule{},
		})
		return
	}

	respondOK(c, gin.H{"rules": rules})
}

// AddRule adds a new rule with input validation
func AddRule(c *gin.Context) {
	var req firewall.Rule
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "Invalid rule payload: "+err.Error())
		return
	}

	req.Port = strings.TrimSpace(req.Port)
	if req.Port == "" {
		respondError(c, http.StatusBadRequest, "Port parameter is required")
		return
	}

	// Validate & sanitize inputs
	if req.Direction != firewall.DirectionIn && req.Direction != firewall.DirectionOut {
		req.Direction = firewall.DirectionIn
	}
	if req.Action != firewall.ActionAllow && req.Action != firewall.ActionDeny {
		req.Action = firewall.ActionAllow
	}
	if req.Protocol == "" {
		req.Protocol = firewall.ProtoTCP
	}

	if err := firewall.AddRule(req); err != nil {
		respondError(c, http.StatusInternalServerError, "Failed to add rule: "+err.Error())
		return
	}

	respondOK(c, gin.H{"message": "Firewall rule added successfully"})
}

// DeleteRule removes a rule
func DeleteRule(c *gin.Context) {
	var req firewall.Rule
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "Invalid rule payload: "+err.Error())
		return
	}

	if err := firewall.DeleteRule(req); err != nil {
		respondError(c, http.StatusInternalServerError, "Failed to delete rule: "+err.Error())
		return
	}

	respondOK(c, gin.H{"message": "Firewall rule deleted successfully"})
}
