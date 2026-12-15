package containerapps

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

// installing holds the folders of installs in progress: two installs must not take one folder.
var installing = struct {
	sync.Mutex
	paths map[string]bool
}{paths: map[string]bool{}}

// domainOwner names who else uses a domain: "the app <title>", "a web site", or "" for nobody. The app
// with the ID except, and the site left by an app deleted with its data kept in appPath, do not count.
func domainOwner(domain string, except uint, appPath string) (string, error) {
	if domain == "" {
		return "", nil
	}
	db := repository.GetDB()
	var app repository.Application
	if err := db.Where("LOWER(domain) = ? AND id <> ?", strings.ToLower(domain), except).Limit(1).Find(&app).Error; err != nil {
		return "", errs.Wrap(err, "Failed to look up the domain")
	}
	if app.ID != 0 {
		return "the app " + app.Title, nil
	}
	var site repository.WebConfig
	if err := db.Where("LOWER(domain) = ?", strings.ToLower(domain)).Limit(1).Find(&site).Error; err != nil {
		return "", errs.Wrap(err, "Failed to look up the domain")
	}
	if site.ID != 0 && site.RootPath != appPath {
		return "a web site", nil
	}
	return "", nil
}

// failDomainUsed answers 409 and reports true when another app or a site uses the domain.
func failDomainUsed(c *gin.Context, domain string, except uint, appPath string) bool {
	owner, err := domainOwner(domain, except, appPath)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return true
	}
	if owner != "" {
		errs.Fail(c, http.StatusConflict, fmt.Sprintf("%s is already used by %s", domain, owner))
		return true
	}
	return false
}

// reserveInstall keeps other installs out of appPath until release, after checking that no app has
// the folder or the domain. Otherwise it answers 409.
func reserveInstall(c *gin.Context, appPath, domain string) (release func(), ok bool) {
	installing.Lock()
	defer installing.Unlock()
	if installing.paths[appPath] {
		errs.Fail(c, http.StatusConflict, "Another app is being installed in "+appPath)
		return nil, false
	}
	var count int64
	if err := repository.GetDB().Model(&repository.Application{}).Where("path = ?", appPath).Count(&count).Error; err != nil {
		errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to look up the folder"))
		return nil, false
	}
	if count > 0 {
		errs.Fail(c, http.StatusConflict, "Another app already uses "+appPath)
		return nil, false
	}
	if failDomainUsed(c, domain, 0, appPath) {
		return nil, false
	}
	installing.paths[appPath] = true
	return func() {
		installing.Lock()
		defer installing.Unlock()
		delete(installing.paths, appPath)
	}, true
}
