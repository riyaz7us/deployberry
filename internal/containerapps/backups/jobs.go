// Package backups stores snapshots of container apps with restic, on this server and on S3, and
// restores them.
package backups

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/live"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// States of a backup, its copy on S3 and its restore.
const (
	statusQueued    = "queued"
	statusRunning   = "running"
	statusCompleted = "completed"
	statusFailed    = "failed"
	statusDeleting  = "deleting"
)

const (
	triggerManual        = "manual"
	triggerScheduled     = "scheduled"
	triggerBeforeRestore = "before-restore"

	jobTimeout = 24 * time.Hour
)

var dockerClient = docker.New()

// jobs lets one job run at a time: each can keep the disk and the network busy, and restic has to be
// alone in a repository to delete from it.
var jobs sync.Mutex

func runJob(job func(ctx context.Context)) {
	go func() {
		jobs.Lock()
		defer jobs.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
		defer cancel()
		job(ctx)
	}()
}

// Start prepares backups. After a panel that was stopped during a job, it also puts back what that
// job had changed. From then on, it makes scheduled backups. Call it once, before serving requests.
func Start() {
	if err := os.MkdirAll(globals.BACKUPS_DIR, 0700); err != nil {
		errs.Log("[backup]", err)
	}
	_ = os.Chmod(globals.BACKUPS_DIR, 0700) // older installers made it readable for everyone
	if err := ensurePassword(); err != nil {
		errs.Log("[backup] Failed to create the recovery key:", err)
	}

	active := []string{statusQueued, statusRunning}
	for _, reset := range []struct {
		column string
		states []string
		update map[string]any
	}{
		{"status", active, map[string]any{"status": statusFailed, "error": "The panel was stopped during the backup"}},
		{"status", []string{statusDeleting}, map[string]any{"status": statusCompleted, "error": "Deleting was interrupted. Try again."}},
		{"remote_status", active, map[string]any{"remote_status": statusFailed, "remote_error": "The panel was stopped during the copy"}},
		{"restore_status", active, map[string]any{"restore_status": statusFailed, "restore_error": "The panel was stopped during the restore. The previous state was put back."}},
	} {
		err := repository.GetDB().Model(&repository.Backup{}).Where(reset.column+" IN ?", reset.states).Updates(reset.update).Error
		if err != nil {
			errs.Log("[backup] Failed to reset interrupted jobs:", err)
		}
	}
	recoverInterrupted()
	go runSchedules()
}

// view is a backup as the API returns it.
type view struct {
	ID            uint       `json:"id"`
	ApplicationID uint       `json:"application_id"`
	AppName       string     `json:"app_name"`
	AppExists     bool       `json:"app_exists"`
	Trigger       string     `json:"trigger"`
	StopApp       bool       `json:"stop_app"`
	Status        string     `json:"status"`
	Progress      string     `json:"progress,omitempty"` // what is being done at the moment
	Error         string     `json:"error,omitempty"`
	Warnings      []string   `json:"warnings"`
	Contents      []string   `json:"contents"`
	Size          int64      `json:"size"`
	Added         int64      `json:"added"`
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	Local         bool       `json:"local"`  // stored on this server
	Remote        bool       `json:"remote"` // stored on S3
	RemoteStatus  string     `json:"remote_status,omitempty"`
	RemoteError   string     `json:"remote_error,omitempty"`
	RestoreStatus string     `json:"restore_status,omitempty"`
	RestoreError  string     `json:"restore_error,omitempty"`
	RestoredAt    *time.Time `json:"restored_at,omitempty"`
}

// list returns the newest backups first, of one app or of all for 0.
func list(appID uint) ([]view, error) {
	var records []repository.Backup
	query := repository.GetDB().Order("id DESC")
	if appID != 0 {
		query = query.Where("application_id = ?", appID)
	}
	if err := query.Find(&records).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the backups")
	}
	var appIDs []uint
	if err := repository.GetDB().Model(&repository.Application{}).Pluck("id", &appIDs).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the applications")
	}
	exists := make(map[uint]bool, len(appIDs))
	for _, id := range appIDs {
		exists[id] = true
	}

	views := make([]view, len(records))
	for i, b := range records {
		views[i] = view{
			ID: b.ID, ApplicationID: b.ApplicationID, AppName: b.AppName, AppExists: exists[b.ApplicationID],
			Trigger: b.Trigger, StopApp: b.StopApp, Status: b.Status, Progress: progress.get(b.ID), Error: b.Error,
			Warnings: fromJSON(b.Warnings), Contents: fromJSON(b.Contents), Size: b.Size, Added: b.Added,
			CreatedAt: b.CreatedAt, FinishedAt: b.FinishedAt,
			Local: b.LocalSnapshot != "", Remote: b.RemoteSnapshot != "", RemoteStatus: b.RemoteStatus, RemoteError: b.RemoteError,
			RestoreStatus: b.RestoreStatus, RestoreError: b.RestoreError, RestoredAt: b.RestoredAt,
		}
	}
	return views, nil
}

func toJSON(values []string) string {
	data, _ := json.Marshal(values)
	return string(data)
}

func fromJSON(data string) []string {
	var values []string
	_ = json.Unmarshal([]byte(data), &values)
	if values == nil {
		return []string{}
	}
	return values
}

// changes reports every change to a backup's record or progress.
var changes = live.NewBroadcast()

// update changes columns of a backup's record.
func update(b *repository.Backup, columns map[string]any) {
	if err := repository.GetDB().Model(b).Updates(columns).Error; err != nil {
		errs.Log(fmt.Sprintf("[backup] Failed to update the record of backup %d:", b.ID), err)
	}
	changes.Notify()
}

// progress says what is being done with a backup, while something is.
var progress = &progressTexts{texts: make(map[uint]string)}

type progressTexts struct {
	mu    sync.Mutex
	texts map[uint]string
}

func (p *progressTexts) get(id uint) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.texts[id]
}

func (p *progressTexts) set(id uint, text string) {
	p.mu.Lock()
	if text == "" {
		delete(p.texts, id)
	} else {
		p.texts[id] = text
	}
	p.mu.Unlock()
	changes.Notify()
}

// percent returns a function that shows a step together with its percentage.
func (p *progressTexts) percent(id uint, step string) func(int) {
	p.set(id, step)
	return func(percent int) { p.set(id, fmt.Sprintf("%s (%d%%)", step, percent)) }
}

// watch publishes the backups of an app, or all for 0, after every change.
func watch(appID uint) live.Source {
	return func(ctx context.Context, publish func(any)) {
		changed, unsubscribe := changes.Subscribe()
		defer unsubscribe()
		for {
			if views, err := list(appID); err != nil {
				errs.Log("[backup]", err)
			} else {
				publish(views)
			}
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	}
}
