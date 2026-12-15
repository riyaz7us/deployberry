package containerapps

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"

	"github.com/gin-gonic/gin"
)

// The app's site is published and removed through these. Tests replace them.
var (
	publishSite = ConfigureAppWebserver
	removeSite  = webservers.DeleteWebConfig
)

// changeDomain gives an app another domain, or none. The new site is published first and the old
// one removed last, so that a failure leaves the app as it was. The app's folder keeps its name.
func changeDomain(c *gin.Context) {
	var req struct {
		Domain *string `json:"domain" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	domain := strings.ToLower(strings.TrimSpace(*req.Domain))
	if domain != "" && !webservers.ValidDomain(domain) {
		errs.Fail(c, http.StatusBadRequest, "Invalid domain name format")
		return
	}
	app, containerApp, ok := loadContainerApp(c)
	if !ok {
		return
	}
	unlock, ok := lockForRequest(c, app.ID, "domain")
	if !ok {
		return
	}
	defer unlock()
	if domain == app.Domain {
		c.JSON(http.StatusOK, gin.H{"success": true, "domain": domain, "steps": []StepResult{}, "status": app.Status})
		return
	}
	if app.Status == StatusInstalling {
		errs.Fail(c, http.StatusConflict, "The app is being installed")
		return
	}
	if storedTemplate(containerApp) == nil {
		errs.Respond(c, http.StatusConflict, errNoTemplate)
		return
	}
	if failDomainUsed(c, domain, app.ID, app.Path) {
		return
	}

	previous := app.Domain
	if err := storeDomain(app, domain); err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	var warning string
	if domain != "" {
		err := publishSite(app)
		if webservers.IsCaddyUnavailable(err) {
			warning = errs.Message(err) // the site is saved and published when Caddy starts
		} else if err != nil {
			restoreDomain(app, containerApp, previous, false)
			errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to publish %s: %w", domain, err), gin.H{"steps": []StepResult{}})
			return
		}
	}
	steps, err := applySettings(app, containerApp)
	if err != nil {
		restoreDomain(app, containerApp, previous, true)
		refreshAfterAction(app)
		if steps == nil {
			steps = []StepResult{}
		}
		errs.Respond(c, http.StatusInternalServerError, fmt.Errorf("Failed to change the domain: %w", err), gin.H{"steps": steps})
		return
	}
	refreshAfterAction(app)
	if previous != "" {
		removeSite(previous)
	}

	response := gin.H{"success": true, "domain": domain, "steps": steps, "status": app.Status}
	if warning != "" {
		response["warning"] = warning
	}
	c.JSON(http.StatusOK, response)
}

func storeDomain(app *repository.Application, domain string) error {
	app.Domain = domain
	return errs.Wrap(repository.GetDB().Model(app).Update("domain", domain).Error, "Failed to save the domain")
}

// restoreDomain puts the previous domain back after a failed change: it removes the new site and,
// when the app's files were already rewritten, applies the settings again.
func restoreDomain(app *repository.Application, containerApp *repository.ContainerApp, previous string, reapply bool) {
	failed := app.Domain
	if err := storeDomain(app, previous); err != nil {
		errs.Log("[domain] "+app.Title+":", err)
	}
	if failed != "" {
		removeSite(failed)
	}
	if reapply {
		if _, err := applySettings(app, containerApp); err != nil && !errors.Is(err, errNoTemplate) {
			errs.Log("[domain] Restoring "+app.Title+":", err)
		}
	}
}
