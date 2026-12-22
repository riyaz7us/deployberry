package firewall

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/firewall"

	"github.com/gin-gonic/gin"
)

// respondOK sends a successful answer with the given fields
func respondOK(c *gin.Context, data gin.H) {
	data["success"] = true
	c.JSON(http.StatusOK, data)
}

// statusOf is 400 for a change that is refused, rather than one that failed
func statusOf(err error) int {
	if errors.Is(err, firewall.ErrProtected) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// GetStatus returns the active firewall status
func GetStatus(c *gin.Context) {
	status, err := firewall.GetStatus()
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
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
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}

	respondOK(c, gin.H{"message": "Firewall enabled successfully"})
}

// Disable deactivates the firewall engine
func Disable(c *gin.Context) {
	if err := firewall.Disable(); err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}

	respondOK(c, gin.H{"message": "Firewall disabled successfully"})
}

// ListRules lists all active firewall rules
func ListRules(c *gin.Context) {
	rules, err := firewall.ListRules()
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err, gin.H{"rules": []firewall.Rule{}})
		return
	}

	respondOK(c, gin.H{"rules": rules})
}

// AddRule adds a new rule with input validation
func AddRule(c *gin.Context) {
	var req firewall.Rule
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, fmt.Errorf("Invalid rule payload: %w", err))
		return
	}

	req.Port = strings.TrimSpace(req.Port)
	if req.Port == "" {
		errs.Fail(c, http.StatusBadRequest, "Port parameter is required")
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
		errs.Respond(c, statusOf(err), fmt.Errorf("Failed to add the rule: %w", err))
		return
	}

	respondOK(c, gin.H{"message": "Firewall rule added successfully"})
}

// DeleteRule removes a rule
func DeleteRule(c *gin.Context) {
	var req firewall.Rule
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, fmt.Errorf("Invalid rule payload: %w", err))
		return
	}

	if err := firewall.DeleteRule(req); err != nil {
		errs.Respond(c, statusOf(err), fmt.Errorf("Failed to delete the rule: %w", err))
		return
	}

	respondOK(c, gin.H{"message": "Firewall rule deleted successfully"})
}
