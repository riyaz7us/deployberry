package databases

import (
	"github.com/riyaz7us/deployberry/internal/native/models"
	"github.com/riyaz7us/deployberry/internal/native/databases/common"
	"github.com/riyaz7us/deployberry/internal/native/utils"
	"fmt"
	"net/http"
	"regexp"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
	"github.com/riyaz7us/deployberry/internal/native/system/installer"
	"github.com/riyaz7us/deployberry/internal/native/system/manifest"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

type DatabaseRequest struct {
	Version  string `json:"version"`
	Password string `json:"password"`
}

func parseRequest(c *gin.Context) DatabaseRequest {
	var req DatabaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		req.Version = c.Query("version")
		req.Password = c.Query("password")
	}
	return req
}

func ListVersions(c *gin.Context) {
	dbName := c.Param("db")
	m, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	db := repository.GetDB()
	var dbServer models.DatabaseServer
	installed := false
	if err := db.Where("type = ?", dbName).First(&dbServer).Error; err == nil {
		installed = true
	}

	// The installed version is listed as well when it is not one that is offered
	versions := m.Versions
	if installed && !slices.ContainsFunc(versions, func(v string) bool { return isRelease(dbServer.Version, v) }) {
		versions = append([]string{dbServer.Version}, versions...)
	}

	var entries []common.DBVersion
	for _, v := range versions {
		isThisVersion := installed && isRelease(dbServer.Version, v)
		entry := common.DBVersion{
			Version:   v,
			Installed: isThisVersion,
			Active:    isThisVersion && dbServer.Active,
		}
		if isThisVersion {
			entry.RootPassword = dbServer.RootPassword
			entry.Port = dbServer.Port
		}
		entries = append(entries, entry)
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": entries})
}

func GetCurrentVersion(c *gin.Context) {
	dbName := c.Param("db")
	db := repository.GetDB()
	var dbServer models.DatabaseServer
	if err := db.Where("type = ? AND active = ?", dbName, true).First(&dbServer).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "version": ""})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "version": dbServer.Version})
}

func InstallDatabase(c *gin.Context) {
	dbName := c.Param("db")
	req := parseRequest(c)

	if req.Password == "" {
		if pass, err := utils.GenerateSecurePassword(16); err == nil {
			req.Password = pass
		}
	}

	offered, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": fmt.Sprintf("Failed to load the %s manifest", dbName),
			"error":   err.Error(),
		})
		return
	}
	if req.Version == "" && len(offered.Versions) > 0 {
		req.Version = offered.Versions[0]
	}
	if !slices.Contains(offered.Versions, req.Version) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   fmt.Sprintf("%s version '%s' is not available. Available versions: %s", dbName, req.Version, strings.Join(offered.Versions, ", ")),
		})
		return
	}

	data := map[string]interface{}{
		"Version":         req.Version,
		"Password":        req.Password,
		"CurrentPassword": currentRootPassword(dbName),
	}

	m, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), data)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	runner := installer.NewRunner()
	steps, err := runner.RunAction(m, "install")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	// Record what was really installed: some distributions only have their own version
	version := installedVersion(dbName)
	if version == "" {
		version = req.Version
	} else if !isRelease(version, req.Version) {
		steps = append(steps, installer.SystemStepResult{
			Label: fmt.Sprintf("Installed %s %s, the version of this system, instead of %s", dbName, version, req.Version),
		})
	}

	// Persist to DB
	db := repository.GetDB()
	dbRecord := models.DatabaseServer{
		Type: dbName,
	}
	_ = db.Where("type = ?", dbName).FirstOrCreate(&dbRecord).Error
	dbRecord.Version = version
	if req.Password != "" {
		dbRecord.RootPassword = req.Password
	}
	// Assign standard ports
	switch dbName {
	case "mysql", "mariadb":
		dbRecord.Port = 3306
	case "postgres":
		dbRecord.Port = 5432
	case "redis":
		dbRecord.Port = 6379
	case "mongodb":
		dbRecord.Port = 27017
	}
	dbRecord.Active = true // Active after successful install
	db.Save(&dbRecord)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("%s installed", dbName), "steps": steps})
}

func UninstallDatabase(c *gin.Context) {
	dbName := c.Param("db")

	m, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), map[string]interface{}{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	runner := installer.NewRunner()
	steps, err := runner.RunAction(m, "uninstall")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	// The data directory can survive, and a later install then needs its root password
	db := repository.GetDB()
	if password := currentRootPassword(dbName); password != "" {
		db.Where(repository.Config{Key: previousPasswordKey(dbName)}).
			Assign(repository.Config{Value: password}).
			FirstOrCreate(&repository.Config{})
	}
	db.Where("type = ?", dbName).Delete(&models.DatabaseServer{})

	c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("%s uninstalled", dbName), "steps": steps})
}

func ConfigurePassword(c *gin.Context) {
	dbName := c.Param("db")
	req := parseRequest(c)

	if req.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Password parameter is required"})
		return
	}

	data := map[string]interface{}{
		"Password":        req.Password,
		"CurrentPassword": currentRootPassword(dbName),
	}

	m, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), data)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	runner := installer.NewRunner()
	steps, err := runner.RunAction(m, "configure_password")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	// Persist to DB
	db := repository.GetDB()
	db.Model(&models.DatabaseServer{}).Where("type = ?", dbName).Update("root_password", req.Password)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("Password configured for %s", dbName), "steps": steps})
}

func ActivateDatabase(c *gin.Context) {
	dbName := c.Param("db")
	m, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), map[string]interface{}{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	runner := installer.NewRunner()
	steps, err := runner.RunAction(m, "activate")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	// Update DB to active
	db := repository.GetDB()
	db.Model(&models.DatabaseServer{}).Where("type = ?", dbName).Update("active", true)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("Activated %s", dbName), "steps": steps})
}

func DeactivateDatabase(c *gin.Context) {
	dbName := c.Param("db")
	m, err := manifest.LoadAndRender(fmt.Sprintf("%s.yaml", dbName), map[string]interface{}{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	runner := installer.NewRunner()
	steps, err := runner.RunAction(m, "deactivate")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	// Update DB to inactive
	db := repository.GetDB()
	db.Model(&models.DatabaseServer{}).Where("type = ?", dbName).Update("active", false)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": fmt.Sprintf("Deactivated %s", dbName), "steps": steps})
}

func previousPasswordKey(dbName string) string {
	return dbName + "_previous_root_password"
}

// currentRootPassword returns the root password that was set by this or an earlier install, if any.
func currentRootPassword(dbName string) string {
	db := repository.GetDB()
	var dbServer models.DatabaseServer
	if db.Where("type = ?", dbName).Limit(1).Find(&dbServer); dbServer.RootPassword != "" {
		return dbServer.RootPassword
	}
	var previous repository.Config
	db.Where("key = ?", previousPasswordKey(dbName)).Limit(1).Find(&previous)
	return previous.Value
}

// isRelease reports whether version belongs to a release series, like 11.8.5 to 11.8.
func isRelease(version, series string) bool {
	return version == series || strings.HasPrefix(version, series+".")
}

var (
	// The client of older MariaDB releases prints its own version first: "Ver 15.1 Distrib 10.11.14-MariaDB"
	mariaDBVersionRegex = regexp.MustCompile(`(\d+(?:\.\d+)+)-MariaDB`)
	versionRegex        = regexp.MustCompile(`\d+(?:\.\d+)+`)
)

func parseVersion(dbName, output string) string {
	if dbName == "mariadb" {
		if match := mariaDBVersionRegex.FindStringSubmatch(output); match != nil {
			return match[1]
		}
		return ""
	}
	return versionRegex.FindString(output)
}

// installedVersion asks the database itself for its version, e.g. "11.8.5".
func installedVersion(dbName string) string {
	output, ok := versionOutput(dbName)
	if !ok {
		return ""
	}
	return parseVersion(dbName, output)
}

func versionOutput(dbName string) (string, bool) {
	switch dbName {
	case "mysql":
		return checkMySQL()
	case "mariadb":
		return checkMariaDB()
	case "postgres":
		return shell.GetCommandVersion("psql --version")
	case "redis":
		return shell.GetCommandVersion("redis-server --version")
	case "mongodb":
		version, ok := shell.GetCommandVersion("mongod --version")
		return strings.Split(version, "\n")[0], ok
	case "sqlite":
		return shell.GetCommandVersion("sqlite3 --version")
	}
	return "", false
}

func checkMySQL() (string, bool) {
	if out, ok := shell.GetCommandVersion("mysql --version"); ok {
		if !strings.Contains(strings.ToLower(out), "mariadb") {
			return out, true
		}
	}
	return "", false
}

func checkMariaDB() (string, bool) {
	if out, ok := shell.GetCommandVersion("mariadb --version"); ok {
		return out, true
	}
	if out, ok := shell.GetCommandVersion("mysql --version"); ok {
		if strings.Contains(strings.ToLower(out), "mariadb") {
			return out, true
		}
	}
	return "", false
}

func HardCheckAll(c *gin.Context) {
	dbParam := c.DefaultQuery("db", "")
	var databasesToCheck []string
	if dbParam == "" {
		databasesToCheck = []string{"mysql", "postgres", "redis", "mongodb", "sqlite", "mariadb"}
	} else {
		databasesToCheck = strings.Split(dbParam, ",")
	}

	data := map[string]any{}
	for _, db := range databasesToCheck {
		dbClean := strings.TrimSpace(strings.ToLower(db))
		version, ok := versionOutput(dbClean)
		if ok && dbClean == "mysql" {
			data["mysql_type"] = "mysql"
		}
		if ok && version != "" {
			data[dbClean] = version
		} else {
			data[dbClean] = ""
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func CheckAll(c *gin.Context) {
	db := repository.GetDB()
	var databaseServers []models.DatabaseServer
	err := db.Find(&databaseServers).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve installed database servers",
		})
		return
	}

	data := gin.H{
		"mysql":    "",
		"mariadb":  "",
		"redis":    "",
		"postgres": "",
		"sqlite":   "",
		"mongodb":  "",
	}

	for _, server := range databaseServers {
		if server.Active && server.Version != "" {
			data[server.Type] = server.Version
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
