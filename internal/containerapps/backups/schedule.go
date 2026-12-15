package backups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const (
	scheduleInterval = 30 * time.Second // how often the scheduler looks for due backups
	minBackupGap     = 15 * time.Minute // between two runs of a schedule
	retryInterval    = time.Hour        // between attempts to copy backups to S3 that failed before
)

var (
	// The parser also takes time zones, but crashes on some invalid ones
	cronRegex  = regexp.MustCompile(`^[0-9A-Za-z*,/ -]+$`)
	cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
)

// parseCron reads a schedule of five fields, in the server's time zone.
func parseCron(spec string) (cron.Schedule, error) {
	if !cronRegex.MatchString(spec) {
		return nil, errors.New("enter the schedule as five cron fields, such as 0 3 * * *")
	}
	schedule, err := cronParser.Parse(spec)
	if err != nil {
		return nil, fmt.Errorf("invalid schedule: %w", err)
	}
	previous := schedule.Next(time.Now())
	if previous.IsZero() {
		return nil, errors.New("this schedule never runs")
	}
	for range 100 { // enough to see every minute of an irregular hour
		next := schedule.Next(previous)
		if next.IsZero() {
			break
		}
		if next.Sub(previous) < minBackupGap {
			return nil, fmt.Errorf("backups must be at least %d minutes apart", int(minBackupGap.Minutes()))
		}
		previous = next
	}
	return schedule, nil
}

// runSchedules starts backups when they are due, for as long as the panel runs. One that was missed
// while the server was off is made once, as soon as docker is available.
func runSchedules() {
	lastRetry := time.Now()
	var retrying atomic.Bool // also while it waits for a long backup; more than one would pile up
	for {
		time.Sleep(scheduleInterval)
		startDue(time.Now())
		if time.Since(lastRetry) >= retryInterval && retrying.CompareAndSwap(false, true) {
			lastRetry = time.Now()
			runJob(func(ctx context.Context) {
				defer retrying.Store(false)
				retryUploads(ctx)
			})
		}
	}
}

func startDue(now time.Time) {
	var due []repository.BackupSchedule
	if err := repository.GetDB().Where("enabled = ?", true).Find(&due).Error; err != nil {
		errs.Log("[backup] Failed to load the schedules:", err)
		return
	}
	// Not in SQL: SQLite stores times as text, which sorts wrongly when the time zone's offset changes
	due = slices.DeleteFunc(due, func(s repository.BackupSchedule) bool { return s.NextRunAt == nil || s.NextRunAt.After(now) })
	if len(due) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := dockerClient.ComposeContainers(ctx); err != nil {
		return // they stay due
	}
	for i := range due {
		if err := startScheduled(&due[i], now); err != nil {
			errs.Log(fmt.Sprintf("[backup] Schedule of application %d:", due[i].ApplicationID), err)
		}
	}
}

func startScheduled(s *repository.BackupSchedule, now time.Time) error {
	starting.Lock()
	defer starting.Unlock()
	if busy(s.ApplicationID) {
		return nil // it stays due until the running backup or restore is done
	}
	var app repository.Application
	err := repository.GetDB().Where("id = ?", s.ApplicationID).First(&app).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errs.Wrap(repository.GetDB().Delete(s).Error, "Failed to delete the schedule of a deleted app")
	}
	if err != nil {
		return errs.Wrap(err, "Failed to load the app")
	}
	schedule, err := parseCron(s.Cron)
	if err != nil {
		return err
	}

	// Saved first: a backup that cannot even be started must not be tried again every few seconds
	next := schedule.Next(now)
	if err := repository.GetDB().Model(s).Updates(map[string]any{"last_run_at": now, "next_run_at": next}).Error; err != nil {
		return errs.Wrap(err, "Failed to save the next run of the schedule")
	}
	_, err = queueBackup(app, triggerScheduled, s.StopApp)
	return err
}

// retryUploads copies backups to S3 that could not be copied before. It stops at the first failure,
// because the others would fail for the same reason.
func retryUploads(ctx context.Context) {
	config, err := loadSettings()
	if err != nil || !config.S3.Enabled {
		return
	}
	var failed []repository.Backup
	if err := repository.GetDB().Where("status = ? AND remote_status = ? AND local_snapshot <> ''", statusCompleted, statusFailed).
		Order("id").Find(&failed).Error; err != nil {
		errs.Log("[backup]", err)
		return
	}
	for i := range failed {
		b := &failed[i]
		update(b, map[string]any{"remote_status": statusQueued})
		upload(ctx, b)
		if b.RemoteStatus != statusCompleted {
			return
		}
	}
}

// scheduleView is a schedule as the API uses it.
type scheduleView struct {
	Enabled    bool                 `json:"enabled"`
	Cron       string               `json:"cron"`
	StopApp    bool                 `json:"stop_app"`
	KeepLocal  repository.Retention `json:"keep_local"`
	KeepRemote repository.Retention `json:"keep_remote"`
	NextRunAt  *time.Time           `json:"next_run_at,omitempty"`
	LastRunAt  *time.Time           `json:"last_run_at,omitempty"`
}

func viewOf(s *repository.BackupSchedule) *scheduleView {
	v := &scheduleView{Enabled: s.Enabled, Cron: s.Cron, StopApp: s.StopApp, KeepLocal: s.KeepLocal, KeepRemote: s.KeepRemote, LastRunAt: s.LastRunAt}
	if s.Enabled {
		v.NextRunAt = s.NextRunAt
	}
	return v
}

// defaultSchedule is suggested for apps without one.
func defaultSchedule() *scheduleView {
	return &scheduleView{
		Cron:       "0 3 * * *",
		KeepLocal:  repository.Retention{Last: 7},
		KeepRemote: repository.Retention{Last: 7, Daily: 30, Monthly: 6},
	}
}

func findSchedule(appID uint) (*repository.BackupSchedule, error) {
	var s repository.BackupSchedule
	err := repository.GetDB().Where("application_id = ?", appID).Limit(1).Find(&s).Error
	return &s, err
}

// loadContainerApp finds the app of a request, or responds with an error.
func loadContainerApp(c *gin.Context) (*repository.Application, bool) {
	var app repository.Application
	if err := repository.GetDB().Where("id = ?", c.Param("id")).First(&app).Error; err != nil {
		errs.Fail(c, http.StatusNotFound, "Application not found")
		return nil, false
	}
	if app.Language != "docker" {
		errs.Fail(c, http.StatusBadRequest, "Only container apps can be backed up")
		return nil, false
	}
	return &app, true
}

func getSchedule(c *gin.Context) {
	app, ok := loadContainerApp(c)
	if !ok {
		return
	}
	s, err := findSchedule(app.ID)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	respondSchedule(c, s)
}

// respondSchedule also says where backups are stored, because that decides which retention applies,
// and the server's time, which schedules refer to.
func respondSchedule(c *gin.Context, s *repository.BackupSchedule) {
	config, err := loadSettings()
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	view := defaultSchedule()
	if s.ID != 0 {
		view = viewOf(s)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true, "data": view, "local": config.Local, "s3": config.S3.Enabled,
		"server_time": time.Now().Format(time.RFC3339),
	})
}

func putSchedule(c *gin.Context) {
	app, ok := loadContainerApp(c)
	if !ok {
		return
	}
	var req scheduleView
	if err := c.ShouldBindJSON(&req); err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	schedule, err := parseCron(req.Cron)
	if err == nil {
		err = errors.Join(checkRetention(req.KeepLocal), checkRetention(req.KeepRemote))
	}
	if err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}

	starting.Lock() // the scheduler must not start the old schedule in between
	defer starting.Unlock()
	s, err := findSchedule(app.ID)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	next := schedule.Next(time.Now())
	s.ApplicationID = app.ID
	s.Enabled, s.Cron, s.StopApp, s.KeepLocal, s.KeepRemote = req.Enabled, req.Cron, req.StopApp, req.KeepLocal, req.KeepRemote
	s.NextRunAt = &next
	if err := repository.GetDB().Save(s).Error; err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	respondSchedule(c, s)
}

// listSchedules returns all container apps with their schedule, so that one without is noticed.
func listSchedules(c *gin.Context) {
	var apps []repository.Application
	var schedules []repository.BackupSchedule
	db := repository.GetDB()
	if err := errors.Join(
		db.Where("language = ?", "docker").Order("title").Find(&apps).Error,
		db.Find(&schedules).Error,
	); err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	byApp := make(map[uint]*scheduleView, len(schedules))
	for i := range schedules {
		if schedules[i].Enabled {
			byApp[schedules[i].ApplicationID] = viewOf(&schedules[i])
		}
	}
	type entry struct {
		ApplicationID uint          `json:"application_id"`
		AppName       string        `json:"app_name"`
		Schedule      *scheduleView `json:"schedule"` // null without an active one
	}
	entries := make([]entry, len(apps))
	for i, app := range apps {
		entries[i] = entry{app.ID, app.Title, byApp[app.ID]}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": entries, "server_time": time.Now().Format(time.RFC3339)})
}
