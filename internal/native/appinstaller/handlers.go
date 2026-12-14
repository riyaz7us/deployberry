package appinstaller

import (
	"github.com/riyaz7us/deployberry/internal/native/models"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/native/appinstaller/manifest"
	"github.com/riyaz7us/deployberry/internal/native/databases"
	"github.com/riyaz7us/deployberry/internal/native/dbops"
	"github.com/riyaz7us/deployberry/internal/native/languages"
	"github.com/riyaz7us/deployberry/internal/native/processes"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"

	"github.com/Masterminds/semver/v3"
	"github.com/gin-gonic/gin"
)

// ─────────────────────────────────────────
// VERSION HELPER FUNCTIONS
// ─────────────────────────────────────────

// parseVersionConstraint parses a version constraint and returns required and recommended versions
func parseVersionConstraint(constraint string) (required, recommended string) {
	clean := strings.TrimSpace(constraint)
	if clean == "" {
		return "", ""
	}

	// Handle >=
	if strings.Contains(clean, ">=") {
		parts := strings.Fields(clean)
		for _, part := range parts {
			if strings.HasPrefix(part, ">=") {
				ver := strings.TrimPrefix(part, ">=")
				if ver == "" {
					for idx, p := range parts {
						if p == ">=" && idx+1 < len(parts) {
							return parts[idx+1], "latest"
						}
					}
				} else {
					return ver, "latest"
				}
			}
		}
		return clean, "latest"
	}

	// Handle >
	if strings.Contains(clean, ">") {
		parts := strings.Fields(clean)
		for _, part := range parts {
			if strings.HasPrefix(part, ">") {
				ver := strings.TrimPrefix(part, ">")
				if ver == "" {
					for idx, p := range parts {
						if p == ">" && idx+1 < len(parts) {
							return parts[idx+1], "latest"
						}
					}
				} else {
					return ver, "latest"
				}
			}
		}
		return clean, "latest"
	}

	// Handle caret ^ or tilde ~
	if strings.HasPrefix(clean, "^") {
		required = strings.TrimSpace(strings.TrimPrefix(clean, "^"))
		return required, required
	}
	if strings.HasPrefix(clean, "~") {
		required = strings.TrimSpace(strings.TrimPrefix(clean, "~"))
		return required, required
	}

	// For ranges like "8.1 - 8.4"
	if strings.Contains(clean, "-") {
		parts := strings.Split(clean, "-")
		if len(parts) == 2 {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
	}

	return clean, clean
}

// ─────────────────────────────────────────
// REQUIREMENTS STRUCTURES
// ─────────────────────────────────────────

type RuntimeRequirement struct {
	Name        string `json:"name"`
	Available   bool   `json:"available"`
	Version     string `json:"version"`
	Required    string `json:"required"`    // Required version from manifest
	Recommended string `json:"recommended"` // Recommended version (latest or highest)
}

type DatabaseRequirement struct {
	Selected string      `json:"selected"`
	Options  []DBOptions `json:"options"`
}

type DBOptions struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Available   bool   `json:"available"`
	Required    string `json:"required"`    // Required version from manifest
	Recommended string `json:"recommended"` // Recommended version (latest or highest)
}

// ─────────────────────────────────────────
// REQUEST STRUCTURES
// ─────────────────────────────────────────

type InstallRequest struct {
	Path             string            `json:"path" binding:"required"`
	Domain           string            `json:"domain" binding:"required"`
	AppName          string            `json:"appName" binding:"required"`
	Vars             map[string]string `json:"vars"` // User-provided vars (e.g., ADMIN_EMAIL)
	DeploymentMethod string            `json:"deploymentMethod"`
	DatabaseEngine   string            `json:"databaseEngine"`
	GitRepo          string            `json:"gitRepo"`
	GitBranch        string            `json:"gitBranch"`
	ManualPath       string            `json:"manualPath"`
}

type CommandRequest struct {
	AppPath string `json:"app_path" binding:"required"`
	Command string `json:"command" binding:"required"` // The key from manifest.commands
	Args    string `json:"args"`                       // Optional args if custom command args are defined
}

type AppActionRequest struct {
	AppPath string `json:"app_path" binding:"required"`
}

// ─────────────────────────────────────────
// VERSION CHECKING
// ─────────────────────────────────────────

func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	parts := strings.Split(v, ".")
	for len(parts) < 3 {
		parts = append(parts, "0")
	}
	return strings.Join(parts[:3], ".")
}

// checks if available version matches the constraint using semver library
// Supports: ">=8.1", "<=8.4", ">8.1", "<8.4", "8.1-8.4", "8.2", etc.
func isVersionCompatible(availableVersion, constraint string) bool {
	if constraint == "" || constraint == "latest" {
		return true
	}
	fmt.Println("Checking version compatibility:", availableVersion, constraint)

	// Parse available version
	// "8.2" is automatically interpreted as "8.2.0"
	normalized := normalizeVersion(availableVersion)
	v, err := semver.NewVersion(normalized)
	if err != nil {
		fmt.Println("Error parsing available version:", err)
		return false
	}

	// Parse constraint
	// Natively supports ">=8.0", "8.1-8.4", etc. without regex!
	c, err := semver.NewConstraint(constraint)
	if err != nil {
		fmt.Println("Error parsing constraint:", err)
		return false
	}

	// Check if the version satisfies the constraint
	return c.Check(v)
}

// ─────────────────────────────────────────
// HANDLERS
// ─────────────────────────────────────────

func ListRegistryHandler(c *gin.Context) {
	index, err := FetchRegistryIndex()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "apps": index})
}

func GetRequirementsHandler(c *gin.Context) {
	slug := c.Param("slug")
	m, err := FetchManifest(slug)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}

	// Split requirements into runtime and database

	var runtimeReq *RuntimeRequirement
	var databaseReq *DatabaseRequirement

	var runtimeReqs []RuntimeRequirement
	for _, rt := range m.Runtime {
		if rt.Language != "" {
			required, recommended := parseVersionConstraint(rt.Version)
			req := RuntimeRequirement{
				Name:        rt.Language,
				Available:   false,
				Version:     "",
				Required:    required,
				Recommended: recommended,
			}

			if rt.Language == "static" {
				req.Available = true
				req.Version = "N/A"
			} else {
				// Check if language is available and matches version constraint
				langData, _ := languages.CheckOneService(rt.Language)
				if langData.Version != "" {
					req.Available = isVersionCompatible(langData.Version, rt.Version)
					req.Version = langData.Version
				}
			}
			runtimeReqs = append(runtimeReqs, req)
		}
	}

	if len(runtimeReqs) > 0 {
		runtimeReq = &runtimeReqs[0]
	}

	// Check database requirement if required
	if m.Database.Required {
		databaseReq = &DatabaseRequirement{
			Selected: "",
			Options:  []DBOptions{},
		}

		// Show all database options (installed and not installed)
		// m.Database.Engines is []DatabaseEngine with name and version
		for _, engine := range m.Database.Engines {
			dbData, _ := databases.CheckOneService(engine.Name)

			// Parse version constraint for this database
			required, recommended := parseVersionConstraint(engine.Version)

			// Default values for not installed databases
			version := ""
			available := false

			// Check if database is installed
			if dbData.Version != "" {
				version = dbData.Version
				available = isVersionCompatible(dbData.Version, engine.Version) && dbData.Active
			}

			// Always add the option so users can see what's required
			databaseReq.Options = append(databaseReq.Options, DBOptions{
				Name:        engine.Name,
				Version:     version,
				Available:   available,
				Required:    required,
				Recommended: recommended,
			})

			// Auto-select first available and compatible database
			if available && databaseReq.Selected == "" {
				databaseReq.Selected = engine.Name
			}
		}

		// Fallback: if no compatible database is selected, select the first option
		if databaseReq.Selected == "" && len(databaseReq.Options) > 0 {
			databaseReq.Selected = databaseReq.Options[0].Name
		}
	}

	var inMemoryReqs []DBOptions
	for _, db := range m.InMemory {
		dbData, _ := databases.CheckOneService(db.Name)
		required, recommended := parseVersionConstraint(db.Version)
		version := ""
		available := false
		if dbData.Version != "" {
			version = dbData.Version
			available = isVersionCompatible(dbData.Version, db.Version) && dbData.Active
		}
		inMemoryReqs = append(inMemoryReqs, DBOptions{
			Name:        db.Name,
			Version:     version,
			Available:   available,
			Required:    required,
			Recommended: recommended,
		})
	}

	// Check webserver (nginx / caddy) availability
	// Caddy is the only web server since this release follows master
	nginxAvail := false
	caddyAvail := webservers.IsCaddyAvailable()
	activeServer := ""
	if caddyAvail {
		activeServer = "caddy"
	}

	webserverReq := gin.H{
		"available":     (nginxAvail || caddyAvail),
		"active_server": activeServer,
		"nginx":         nginxAvail,
		"caddy":         caddyAvail,
	}

	// Get deployment methods if deployment is configured
	deployment := GetDeploymentMethods(m)

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"app":        m.DisplayName,
		"icon":       m.Icon,
		"runtime":    runtimeReq,
		"runtimes":   runtimeReqs,
		"database":   databaseReq,
		"in_memory":  inMemoryReqs,
		"webserver":  webserverReq,
		"variables":  m.Variables,
		"deployment": deployment,
	})
}

func ListCommandsHandler(c *gin.Context) {
	slug := c.Param("slug")
	m, err := FetchManifest(slug)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "Manifest not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "commands": m.Commands})
}

// BuildWebConfig constructs a WebConfig object based on the manifest, application directory, domain, and variables
func BuildWebConfig(m *manifest.Manifest, appPath string, domain string, vars map[string]string) webservers.WebConfig {
	if vars == nil {
		vars = make(map[string]string)
	}
	phpVersion := ""
	hasPHP := false
	for _, rt := range m.Runtime {
		if rt.Language == "php" {
			hasPHP = true
			break
		}
	}
	if hasPHP {
		if phpData, err := languages.CheckOneService("php"); err == nil {
			phpVersion = phpData.Version
		}
	}

	// Web root configuration
	webRoot := appPath
	if vars["WEB_ROOT"] != "" && vars["WEB_ROOT"] != "." {
		webRoot = filepath.Join(appPath, vars["WEB_ROOT"])
	} else if m.Webserver.Root != "" && m.Webserver.Root != "." {
		webRoot = filepath.Join(appPath, m.Webserver.Root)
	}

	webCfg := webservers.WebConfig{
		Domain:      domain,
		RootPath:    webRoot,
		PHPVersion:  phpVersion,
		EnableGzip:  true,
		EnableCache: true,
	}

	// Port configuration for proxy mode
	if m.Webserver.Mode == "proxy" {
		port := m.Webserver.Port
		if vars["APP_PORT"] != "" {
			if parsedPort, err := strconv.Atoi(vars["APP_PORT"]); err == nil && parsedPort > 0 {
				port = parsedPort
			}
		}
		if port != 0 {
			webCfg.ReverseProxyURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		}
	}

	return webCfg
}

var domainRegex = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,}$`)

func InstallHandler(c *gin.Context) {
	slug := c.Param("slug") //application name

	appNamePattern := `^[a-zA-Z0-9_-]+( [a-zA-Z0-9_-]+)*$`

	appNameRegex := regexp.MustCompile(appNamePattern)

	var req InstallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	valid := domainRegex.MatchString(req.Domain)

	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Invalid domain! (Use only letters, numbers, and dots, in the form of domain.tld)"})
		return
	}

	validAppName := appNameRegex.MatchString(req.AppName)
	if !validAppName {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Invalid App Name! (Use only letters, numbers, spaces, dashes, and underscores, without leading or trailing spaces)"})
		return
	}

	m, err := FetchManifest(slug)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	log.Printf("[handler] ======= Incoming Install Request for %s (%s) =======", slug, req.Domain)

	appPath := filepath.Join(req.Path, req.Domain)
	if err := os.MkdirAll(appPath, 0755); err != nil {
		log.Printf("[handler] Failed to create directory: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": fmt.Sprintf("Failed to create directory: %v", err)})
		return
	}
	shell.ExecuteCommand(fmt.Sprintf("chown -R panel_apps:www-data %s", shell.EscapeShellArg(appPath)))

	dbName, dbUser, dbPass := "", "", ""
	dbPort := ""
	dbEngine := ""

	// 1. Setup Database (if required)
	if m.Database.Required {
		dbEngine = req.DatabaseEngine
		if dbEngine == "" {
			if len(m.Database.Engines) > 0 {
				dbEngine = m.Database.Engines[0].Name
			}
		}

		if dbEngine == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Database engine is required but none are specified in the manifest"})
			return
		}

		engineValid := slices.ContainsFunc(m.Database.Engines, func(e manifest.DatabaseEngine) bool {
			return e.Name == dbEngine
		})
		if !engineValid {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": fmt.Sprintf("Unsupported database engine: %s", dbEngine)})
			return
		}

		log.Printf("[handler] Setting up database using engine: %s...", dbEngine)
		dbStart := time.Now()
		provider, err := dbops.GetProvider(dbEngine)
		if err != nil {
			log.Printf("[handler] Failed to get database provider: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": fmt.Sprintf("Failed to get database provider: %v", err)})
			return
		}

		result, err := provider.CreateDatabaseInternal(req.AppName)
		if err != nil {
			log.Printf("[handler] Failed to create database: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": fmt.Sprintf("Failed to create database: %v", err)})
			return
		}
		dbName, dbUser, dbPass = result.Database, result.Username, result.Password
		if result.Port != 0 {
			dbPort = strconv.Itoa(result.Port)
		}
		log.Printf("[handler] DB created in %v", time.Since(dbStart))
	}

	// 2. Build base Variables map
	baseVars := map[string]string{
		"APP_PATH": appPath,
		"APP_NAME": req.AppName,
		"DOMAIN":   req.Domain,
		"DB_HOST":  "localhost",
		"DB_NAME":  dbName,
		"DB_USER":  dbUser,
		"DB_PASS":  dbPass,
	}

	if dbPort != "" {
		baseVars["DB_PORT"] = dbPort
	}

	// Pre-populate variables from manifest with their default values first
	for _, v := range m.Variables {
		if v.Default != "" {
			baseVars[v.Key] = v.Default
		}
	}

	// Merge user-provided variables (overriding defaults only if non-empty)
	for k, v := range req.Vars {
		if strings.TrimSpace(v) != "" {
			baseVars[k] = v
		}
	}

	// Add deployment configurations
	if req.DeploymentMethod != "" && req.DeploymentMethod != "none" {
		baseVars["DEPLOYMENT_METHOD"] = req.DeploymentMethod
	}
	if req.GitRepo != "" {
		baseVars["GIT_REPO"] = req.GitRepo
	}
	if req.GitBranch != "" {
		baseVars["GIT_BRANCH"] = req.GitBranch
	}
	if req.ManualPath != "" {
		baseVars["MANUAL_PATH"] = req.ManualPath
	}

	// 3. Merge with system variables
	vars := baseVars

	primaryLang := ""
	if len(m.Runtime) > 0 {
		primaryLang = m.Runtime[0].Language
	}
	varsJSON, _ := json.Marshal(req.Vars)

	db := repository.GetDB()
	app := &repository.Application{
		Path:         appPath,
		Domain:       req.Domain,
		Provider:     slug,
		Title:        req.AppName,
		DisplayName:  m.DisplayName,
		Version:      m.Version,
		Database:     dbEngine, // Save the actual engine type
		DeployMethod: req.DeploymentMethod,
		Status:       "installing",
		Language:     primaryLang,
		Variables:    string(varsJSON),
	}
	if err := db.Create(app).Error; err != nil {
		log.Printf("[handler] Failed to create application record: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": fmt.Sprintf("Failed to register application: %v", err)})
		return
	}

	// Link Database Credentials to this Application if a DB was created
	if m.Database.Required && dbName != "" {
		db.Model(&models.DatabaseCredential{}).Where("database = ?", dbName).Update("app_id", app.ID)
	}

	// 4. Install package manager on-demand if needed
	if vars["PACKAGE_MANAGER"] != "" && vars["PACKAGE_MANAGER"] != "npm" {
		log.Printf("[handler] Installing custom package manager: %s...", vars["PACKAGE_MANAGER"])
		installPackageManager(vars["PACKAGE_MANAGER"])
	}

	// 5. Run Executor
	execStart := time.Now()
	steps, err := RunInstall(m, vars)
	if err != nil {
		log.Printf("[handler] App %s installation failed in %v: %v", req.AppName, time.Since(execStart), err)
		db.Model(app).Update("status", "failed")
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}
	log.Printf("[handler] App %s installed in %v", req.AppName, time.Since(execStart))

	// 5. Publish the domain. The app is installed either way, so a problem here is a warning;
	// the domain can be published again from the app's page.
	warning := ""
	webCfg := BuildWebConfig(m, appPath, req.Domain, vars)
	if err := webservers.CreateWebConfigs(webCfg); err != nil {
		log.Printf("[handler] App %s installed, but its domain was not published: %v", req.AppName, err)
		warning = err.Error()
	}

	// 6. Setup Process Manager
	message := "Installed successfully"
	if startCmd := processStartCommand(m, vars); m.Process.IsManaged() && startCmd != "" {
		if out, err := processes.StartProcess(processName(m, vars), startCmd, appPath); err != nil {
			log.Printf("[handler] App %s installed, but its process did not start: %v (output: %s)", req.AppName, err, out)
			message = fmt.Sprintf("Installed, but the application process did not start: %v", err)
			steps = append(steps, StepResult{Index: len(steps), Name: "Start process", Output: out, Error: err})
		}
	}

	// Ensure all deployed/created/compiled files are owned by the restricted app user and group
	shell.ExecuteCommand(fmt.Sprintf("chown -R panel_apps:www-data %s", shell.EscapeShellArg(appPath)))

	// Update status to installed
	db.Model(app).Update("status", "installed")

	response := gin.H{"success": true, "message": message, "steps": steps}
	if warning != "" {
		response["warning"] = warning
	}
	c.JSON(http.StatusOK, response)
}

// BuildAppVars prepares a complete variables map for an application,
// merging saved custom variables, paths, domain, and linked database credentials.
func BuildAppVars(app *repository.Application) map[string]string {
	vars := make(map[string]string)
	if app == nil {
		return vars
	}
	if app.Variables != "" {
		_ = json.Unmarshal([]byte(app.Variables), &vars)
	}
	if vars == nil {
		vars = make(map[string]string)
	}
	vars["APP_PATH"] = app.Path
	vars["APP_NAME"] = app.Title
	vars["DOMAIN"] = app.Domain

	db := repository.GetDB()
	var dbCreds []models.DatabaseCredential
	if err := db.Where("app_id = ?", app.ID).Find(&dbCreds).Error; err == nil && len(dbCreds) > 0 {
		vars["DB_NAME"] = dbCreds[0].Database
		vars["DB_USER"] = dbCreds[0].Username
		vars["DB_PASS"] = dbCreds[0].Password
		vars["DB_HOST"] = "localhost"
		if dbCreds[0].Port != 0 {
			vars["DB_PORT"] = strconv.Itoa(dbCreds[0].Port)
		}
	}
	return vars
}

func CommandHandler(c *gin.Context) {
	slug := c.Param("slug")
	var req CommandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	m, err := FetchManifest(slug)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	vars := make(map[string]string)
	db := repository.GetDB()
	var app repository.Application
	if err := db.Where("path = ?", req.AppPath).First(&app).Error; err == nil {
		vars = BuildAppVars(&app)
	} else {
		vars["APP_PATH"] = req.AppPath
	}
	vars["ARGS"] = req.Args

	output, err := RunCommand(m, req.Command, vars)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "output": output})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "output": output})
}

func UpdateHandler(c *gin.Context) {
	slug := c.Param("slug")
	var req AppActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	m, err := FetchManifest(slug)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	vars := make(map[string]string)
	db := repository.GetDB()
	var app repository.Application
	if err := db.Where("path = ?", req.AppPath).First(&app).Error; err == nil {
		vars = BuildAppVars(&app)
	} else {
		vars["APP_PATH"] = req.AppPath
	}

	steps, err := RunUpdate(m, vars)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error(), "steps": steps})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Updated successfully", "steps": steps})
}

// shouldDropDatabase and shouldRemoveFiles decide what deleting an app destroys. Manifests are
// downloaded, so one can be missing because of a network error; its opt-outs are then unknown
// and the data is kept.
func shouldDropDatabase(m *manifest.Manifest, keepData bool) bool {
	return !keepData && m != nil && m.Delete.DropDatabase
}

func shouldRemoveFiles(m *manifest.Manifest, keepData bool) bool {
	return !keepData && m != nil && m.Delete.RemoveFiles
}

// DeleteNativeAppInternal cleans up a manifest-based native application.
// It executes manifest hooks (if available), stops process managers, drops web configs and databases,
// deletes application files, and removes all database records, continuing past errors to ensure a clean wipe.
// It returns a message for the user, which says so when data was kept because the manifest was unavailable.
func DeleteNativeAppInternal(app *repository.Application, keepData bool) (string, error) {
	db := repository.GetDB()

	// 1. Prepare variables map
	vars := BuildAppVars(app)

	// Fetch linked database credentials if any for DB cleanup
	var dbCreds []models.DatabaseCredential
	_ = db.Where("app_id = ?", app.ID).Find(&dbCreds).Error

	// 2. Fetch manifest (if available)
	message := "Application deleted successfully"
	m, err := FetchManifest(app.Provider)
	if err != nil {
		log.Printf("[delete] Warning: Manifest '%s' fetch failed: %v. Keeping database and files.", app.Provider, err)
		message = fmt.Sprintf("Application removed, but its manifest could not be loaded, so its database and the files in %s were kept", app.Path)
	}

	// 3. Pre-delete hooks execution
	if m != nil {
		if m.Hooks.PreDelete != "" {
			log.Printf("[delete] Executing hooks.pre_delete for %s...", app.Title)
			if out, err := ExecWithSubstitute(m.Hooks.PreDelete, vars); err != nil {
				log.Printf("[delete] Warning: hooks.pre_delete failed: %v (output: %s)", err, out)
			}
		}

		if m.Delete.PreDelete != "" {
			log.Printf("[delete] Executing delete.pre_delete for %s...", app.Title)
			if out, err := ExecWithSubstitute(m.Delete.PreDelete, vars); err != nil {
				log.Printf("[delete] Warning: delete.pre_delete failed: %v (output: %s)", err, out)
			}
		}
	}

	// 4. Process Manager cleanup
	if err := processes.CleanupProcess(processName(m, vars)); err != nil {
		log.Printf("[delete] Warning: failed to remove process of %s: %v", app.Title, err)
	}

	// 5. Webserver Config Cleanup
	shouldRemoveWebserver := true
	if keepData {
		shouldRemoveWebserver = false
	} else if m != nil && !m.Delete.RemoveWebserverConfig && app.Domain == "" {
		shouldRemoveWebserver = false
	}
	if shouldRemoveWebserver && app.Domain != "" {
		log.Printf("[delete] Removing webserver config for domain %s...", app.Domain)
		webservers.DeleteWebConfigInternal(app.Domain)
		shell.ExecuteCommand("systemctl reload nginx || true")
		shell.ExecuteCommand("systemctl reload caddy || true")
	}

	// 6. Database and User Cleanup
	if shouldDropDatabase(m, keepData) {
		for _, cred := range dbCreds {
			log.Printf("[delete] Dropping database '%s' and user '%s' (%s)...", cred.Database, cred.Username, cred.Type)
			provider, err := dbops.GetProvider(cred.Type)
			if err == nil {
				if err := provider.DeleteDatabaseInternal(cred.Database); err != nil {
					log.Printf("[delete] Warning: failed to delete database %s: %v", cred.Database, err)
				}
				if err := provider.DeleteUserInternal(cred.Username); err != nil {
					log.Printf("[delete] Warning: failed to delete database user %s: %v", cred.Username, err)
				}
			} else {
				log.Printf("[delete] Warning: could not get DB provider for '%s': %v", cred.Type, err)
			}
		}
		db.Where("app_id = ?", app.ID).Delete(&models.DatabaseCredential{})
	}

	// 7. Remove App Files
	if shouldRemoveFiles(m, keepData) {
		appPath := strings.TrimSpace(app.Path)
		if appPath != "" && appPath != "/" && appPath != "/root" && appPath != "/home" && len(appPath) > 3 {
			log.Printf("[delete] Removing application directory: %s", appPath)
			res := shell.ExecuteCommand(fmt.Sprintf("rm -rf %s", shell.EscapeShellArg(appPath)))
			if res.Error != nil {
				log.Printf("[delete] Warning: failed to remove directory %s: %v", appPath, res.Error)
			}
		}
	}

	// 8. Post-Delete Hook
	if m != nil && m.Hooks.PostDelete != "" {
		log.Printf("[delete] Executing hooks.post_delete for %s...", app.Title)
		if out, err := ExecWithSubstitute(m.Hooks.PostDelete, vars); err != nil {
			log.Printf("[delete] Warning: hooks.post_delete failed: %v (output: %s)", err, out)
		}
	}

	// 9. Remove from database
	if err := db.Delete(app).Error; err != nil {
		return "", fmt.Errorf("failed to remove application record from database: %w", err)
	}

	log.Printf("[delete] Application %s (%d) deleted successfully.", app.Title, app.ID)
	return message, nil
}

func DeleteHandler(c *gin.Context) {
	var req AppActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	// 1. Get app details from DB to know what domain/DB to drop
	db := repository.GetDB()
	var app repository.Application
	if err := db.Where("path = ?", req.AppPath).First(&app).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "App not found in database"})
		return
	}

	keepData := c.Query("keep_data") == "true"
	message, err := DeleteNativeAppInternal(&app, keepData)
	if err != nil {
		log.Printf("[delete] Failed to delete %s: %v", app.Title, err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": message})
}

// installPackageManager installs the specified package manager on-demand
func installPackageManager(pm string) {
	checkCmd := fmt.Sprintf("command -v %s", pm)

	switch pm {
	case "yarn":
		if res := shell.ExecuteCommand(checkCmd); !res.Success {
			shell.ExecuteCommand("npm install -g yarn")
		}
	case "pnpm":
		if res := shell.ExecuteCommand(checkCmd); !res.Success {
			shell.ExecuteCommand("npm install -g pnpm")
		}
	case "bun":
		if res := shell.ExecuteCommand(checkCmd); !res.Success {
			shell.ExecuteCommand("curl -fsSL https://bun.sh/install.sh | bash")
		}
	}
	// npm is assumed to be available with Node.js installation
}
