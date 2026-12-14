package backups

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/live"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

// RegisterRoutes adds the backup endpoints to the authenticated API group, and the download of
// backups to the engine: a browser cannot send a login token with a download.
func RegisterRoutes(r *gin.Engine, api *gin.RouterGroup) {
	live.Register("backups", func(arg string) (live.Source, error) {
		if arg == "" {
			return watch(0), nil
		}
		id, err := strconv.ParseUint(arg, 10, 32)
		if err != nil || id == 0 {
			return nil, fmt.Errorf("invalid application ID %q", arg)
		}
		return watch(uint(id)), nil
	})

	api.POST("/applications/:id/backups", createHandler)
	group := api.Group("/backups")
	{
		group.GET("", listHandler)
		group.GET("/settings", getSettings)
		group.PUT("/settings", putSettings)
		group.GET("/recovery-key", getRecoveryKey)
		group.POST("/:id/restore", restoreHandler)
		group.POST("/:id/upload", uploadHandler)
		group.POST("/:id/download", downloadLink)
		group.DELETE("/:id", deleteHandler)
	}
	r.GET("/api/backup-downloads/:token", download)
}

func fail(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"success": false, "error": message})
}

func listHandler(c *gin.Context) {
	var appID uint64
	if arg := c.Query("app_id"); arg != "" {
		var err error
		if appID, err = strconv.ParseUint(arg, 10, 32); err != nil {
			fail(c, http.StatusBadRequest, "Invalid application ID")
			return
		}
	}
	views, err := list(uint(appID))
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": views})
}

// starting makes it a single step to check for running jobs and to add one.
var starting sync.Mutex

func isActive(status string) bool {
	return slices.Contains([]string{statusQueued, statusRunning, statusDeleting}, status)
}

// busy reports whether a backup or restore of the app is waiting or running.
func busy(appID uint) bool {
	active := []string{statusQueued, statusRunning}
	var count int64
	repository.GetDB().Model(&repository.Backup{}).
		Where("application_id = ? AND (status IN ? OR restore_status IN ?)", appID, active, active).Count(&count)
	return count > 0
}

const busyMessage = "A backup or restore of this application is already running"

// bind reads an optional JSON body.
func bind(c *gin.Context, req any) bool {
	if c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func createHandler(c *gin.Context) {
	var req struct {
		StopApp bool `json:"stop_app"`
	}
	if !bind(c, &req) {
		return
	}
	var app repository.Application
	if err := repository.GetDB().Where("id = ?", c.Param("id")).First(&app).Error; err != nil {
		fail(c, http.StatusNotFound, "Application not found")
		return
	}
	if app.Language != "docker" {
		fail(c, http.StatusBadRequest, "Only container apps can be backed up")
		return
	}

	starting.Lock()
	defer starting.Unlock()
	if busy(app.ID) {
		fail(c, http.StatusConflict, busyMessage)
		return
	}
	b, err := queueBackup(app, triggerManual, req.StopApp)
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "Backup started", "id": b.ID})
}

// loadBackup finds a backup, or responds with an error.
func loadBackup(c *gin.Context, completed bool) (*repository.Backup, bool) {
	b := new(repository.Backup)
	if err := repository.GetDB().Where("id = ?", c.Param("id")).First(b).Error; err != nil {
		fail(c, http.StatusNotFound, "Backup not found")
		return nil, false
	}
	if completed && b.Status != statusCompleted {
		fail(c, http.StatusConflict, "The backup is not complete")
		return nil, false
	}
	return b, true
}

func restoreHandler(c *gin.Context) {
	var req struct {
		SafetyBackup *bool `json:"safety_backup"` // true when left out
	}
	if !bind(c, &req) {
		return
	}
	starting.Lock()
	defer starting.Unlock()
	b, ok := loadBackup(c, true)
	if !ok {
		return
	}
	var count int64
	repository.GetDB().Model(&repository.Application{}).Where("id = ?", b.ApplicationID).Count(&count)
	if count == 0 {
		fail(c, http.StatusConflict, "The application was deleted. Its backup can be downloaded, but not restored.")
		return
	}
	if busy(b.ApplicationID) {
		fail(c, http.StatusConflict, busyMessage)
		return
	}
	queueRestore(b, req.SafetyBackup == nil || *req.SafetyBackup)
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "Restore started"})
}

func uploadHandler(c *gin.Context) {
	starting.Lock()
	defer starting.Unlock()
	b, ok := loadBackup(c, true)
	if !ok {
		return
	}
	config, err := loadSettings()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	switch {
	case !config.S3.Enabled:
		fail(c, http.StatusConflict, "S3 storage is turned off")
		return
	case b.LocalSnapshot == "":
		fail(c, http.StatusConflict, "The backup is not stored on this server")
		return
	case isActive(b.RemoteStatus):
		fail(c, http.StatusConflict, "The backup is already being copied")
		return
	}
	update(b, map[string]any{"remote_status": statusQueued, "remote_error": ""})
	runJob(func(ctx context.Context) { upload(ctx, b) })
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "Copy to S3 started"})
}

func deleteHandler(c *gin.Context) {
	starting.Lock()
	defer starting.Unlock()
	b, ok := loadBackup(c, false)
	if !ok {
		return
	}
	if isActive(b.Status) || isActive(b.RemoteStatus) || isActive(b.RestoreStatus) {
		fail(c, http.StatusConflict, "The backup is in use")
		return
	}
	previous := b.Status
	update(b, map[string]any{"status": statusDeleting, "error": ""})
	runJob(func(ctx context.Context) {
		if err := deleteSnapshots(ctx, b); err != nil {
			log.Printf("[backup] Failed to delete backup %d: %v", b.ID, err)
			update(b, map[string]any{"status": previous, "error": "Failed to delete: " + err.Error()})
			return
		}
		if err := repository.GetDB().Delete(b).Error; err != nil {
			log.Printf("[backup] %v", err)
		}
		changes.Notify()
	})
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "Deleting the backup"})
}

func deleteSnapshots(ctx context.Context, b *repository.Backup) error {
	if b.LocalSnapshot != "" {
		repo, err := localRepo()
		if err != nil {
			return err
		}
		if err := repo.Forget(ctx, b.LocalSnapshot); err != nil {
			return err
		}
	}
	if b.RemoteSnapshot == "" {
		return nil
	}
	config, err := loadSettings()
	if err != nil {
		return err
	}
	repo, err := config.remoteRepo()
	if err != nil || repo.URL != b.RemoteURL {
		// The panel no longer has access to that storage
		log.Printf("[backup] The copy of backup %d in %s is left there", b.ID, b.RemoteURL)
		return nil
	}
	return repo.Forget(ctx, b.RemoteSnapshot)
}

func getSettings(c *gin.Context) {
	config, err := loadSettings()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	hasSecret := config.S3.SecretKey != ""
	config.S3.SecretKey = ""
	if config.S3.Folder == "" {
		config.S3.Folder = defaultFolder()
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": config, "has_secret_key": hasSecret})
}

// putSettings saves where backups are stored, after trying it. An empty secret key keeps the saved one.
func putSettings(c *gin.Context) {
	var config settings
	if err := c.ShouldBindJSON(&config); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := loadSettings()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	// Only for the same storage: the saved secret is not for any other server
	if config.S3.SecretKey == "" && normalizeEndpoint(config.S3.Endpoint) == saved.S3.Endpoint && config.S3.AccessKey == saved.S3.AccessKey {
		config.S3.SecretKey = saved.S3.SecretKey
	}
	if err := config.normalize(); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Minute) // restic may have to be downloaded
	defer cancel()
	local, remote, err := config.prepare(ctx)
	if err == nil && remote != nil {
		err = connect(ctx, *remote, local)
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "The settings were not saved: "+err.Error())
		return
	}
	if err := config.save(); err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Backup settings saved"})
}

func getRecoveryKey(c *gin.Context) {
	key, err := password()
	if err != nil {
		fail(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "key": key})
}

// downloads holds the links that were handed out. Each works once, within a minute.
var downloads = struct {
	sync.Mutex
	links map[string]downloadTarget
}{links: make(map[string]downloadTarget)}

type downloadTarget struct {
	backup  *repository.Backup
	expires time.Time
}

func downloadLink(c *gin.Context) {
	b, ok := loadBackup(c, true)
	if !ok {
		return
	}
	if _, _, err := stored(b); err != nil {
		fail(c, http.StatusConflict, err.Error())
		return
	}
	token := rand.Text()
	downloads.Lock()
	defer downloads.Unlock()
	for t, target := range downloads.links {
		if time.Now().After(target.expires) {
			delete(downloads.links, t)
		}
	}
	downloads.links[token] = downloadTarget{b, time.Now().Add(time.Minute)}
	c.JSON(http.StatusOK, gin.H{"success": true, "url": "/api/backup-downloads/" + token})
}

var unsafeFileChars = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

func download(c *gin.Context) {
	token := c.Param("token")
	downloads.Lock()
	target, ok := downloads.links[token]
	delete(downloads.links, token)
	downloads.Unlock()
	if !ok || time.Now().After(target.expires) {
		fail(c, http.StatusNotFound, "This download link has expired")
		return
	}
	b := target.backup
	repo, snapshot, err := stored(b)
	if err != nil {
		fail(c, http.StatusConflict, err.Error())
		return
	}

	name := fmt.Sprintf("%s-%s.tar.gz", unsafeFileChars.ReplaceAllString(b.AppName, "-"), b.CreatedAt.Format("2006-01-02-1504"))
	c.Header("Content-Type", "application/gzip")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "no-store")
	archive, _ := gzip.NewWriterLevel(c.Writer, gzip.BestSpeed)
	if err := repo.DumpTar(c.Request.Context(), snapshot, archive); err != nil {
		log.Printf("[backup] Download of backup %d: %v", b.ID, err)
		abortConnection(c)
		return
	}
	_ = archive.Close()
}

// abortConnection breaks off a response, so that the browser reports a failed download and not a
// complete file. Returning would end the response normally.
func abortConnection(c *gin.Context) {
	writer, ok := c.Writer.(interface{ Unwrap() http.ResponseWriter }) // gin itself refuses after the first write
	if !ok {
		return
	}
	if hijacker, ok := writer.Unwrap().(http.Hijacker); ok {
		if conn, _, err := hijacker.Hijack(); err == nil {
			_ = conn.Close()
		}
	}
}
