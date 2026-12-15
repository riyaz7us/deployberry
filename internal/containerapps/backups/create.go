package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/restic"
)

const (
	manifestVersion = 1
	manifestFile    = "backup.json"
	databasesDir    = "databases"
	reservedSpace   = 500 << 20 // bytes that backups and restores leave free
)

// manifest describes a snapshot. It is stored in it, with everything needed to restore the app.
type manifest struct {
	Version       int                     `json:"version"`
	CreatedAt     time.Time               `json:"created_at"`
	App           repository.Application  `json:"app"`
	ContainerApp  repository.ContainerApp `json:"container_app"`
	SettingsSaved bool                    `json:"settings_saved"` // of ContainerApp, whose JSON leaves it out
	Owner         ownership               `json:"owner"`          // of the app's folder
	contents
}

// stagingDir holds the manifest and the database exports of an app until they are stored. It is the
// same for every backup, because restic recognizes unchanged files by their path.
func stagingDir(appID uint) string {
	return filepath.Join(globals.BACKUPS_DIR, "staging", fmt.Sprintf("app-%d", appID))
}

// queueBackup starts a backup in the background.
func queueBackup(app repository.Application, trigger string, stopApp bool) (*repository.Backup, error) {
	b, err := newRecord(app, trigger, stopApp)
	if err != nil {
		return nil, err
	}
	id := b.ID
	runJob(func(ctx context.Context) {
		unlock, err := containerapps.WaitLockApp(ctx, app.ID, "backup")
		if err != nil {
			finish(b, err)
			return
		}
		err = create(ctx, b)
		unlock()
		if err == nil {
			upload(ctx, b)
			if trigger == triggerScheduled {
				applyRetention(ctx, b)
			}
		}
	})
	return &repository.Backup{ID: id}, nil
}

func newRecord(app repository.Application, trigger string, stopApp bool) (*repository.Backup, error) {
	b := &repository.Backup{ApplicationID: app.ID, AppName: app.Title, Trigger: trigger, StopApp: stopApp, Status: statusQueued}
	if err := repository.GetDB().Create(b).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to create the backup record")
	}
	changes.Notify()
	return b, nil
}

// create makes the snapshot of a new record and stores the outcome in it. The caller holds the app's lock.
func create(ctx context.Context, b *repository.Backup) error {
	update(b, map[string]any{"status": statusRunning})
	err := createSnapshot(ctx, b)
	finish(b, err)
	return err
}

func finish(b *repository.Backup, err error) {
	progress.set(b.ID, "")
	columns := map[string]any{"status": statusCompleted, "finished_at": time.Now()}
	if err != nil {
		errs.Log("[backup] "+b.AppName+":", err)
		columns["status"], columns["error"] = statusFailed, err.Error()
	}
	update(b, columns)
}

func createSnapshot(ctx context.Context, b *repository.Backup) (err error) {
	progress.set(b.ID, "Preparing")
	config, err := loadSettings()
	if err != nil {
		return err
	}
	local, remote, err := config.prepare(ctx)
	if err != nil {
		return err
	}
	target := local
	if local == nil {
		target = remote
		if err := connect(ctx, *remote, nil); err != nil {
			return err
		}
	}

	m, err := describe(ctx, b)
	if err != nil {
		return err
	}
	if err := checkSpace(b, m, local != nil); err != nil {
		return err
	}
	staging := stagingDir(b.ApplicationID)
	if err := os.RemoveAll(staging); err != nil {
		return errs.Wrap(err, "Failed to clear the staging folder")
	}
	defer os.RemoveAll(staging)
	if err := os.MkdirAll(filepath.Join(staging, databasesDir), 0700); err != nil {
		return errs.Wrap(err, "Failed to create the staging folder")
	}

	// Services are stopped before the databases are exported, so that files and databases match
	if len(m.stop) > 0 {
		progress.set(b.ID, "Stopping the app")
		j := &journal{AppID: b.ApplicationID, AppPath: m.App.Path, Start: m.stop}
		if err := j.save(); err != nil {
			return err
		}
		defer func() {
			// Also after a failure or timeout
			startCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
			defer cancel()
			if startErr := compose(startCtx, m.App.Path, append([]string{"start"}, m.stop...)...); startErr != nil {
				err = errors.Join(err, fmt.Errorf("the app could not be started again: %w", startErr))
			}
			err = errors.Join(err, j.remove())
		}()
		if err := compose(ctx, m.App.Path, append([]string{"stop"}, m.stop...)...); err != nil {
			return fmt.Errorf("failed to stop the app: %w", err)
		}
	}

	for _, db := range m.Databases {
		progress.set(b.ID, "Exporting the database of "+db.Service)
		if err := exportDatabase(ctx, db, filepath.Join(staging, databasesDir, db.fileName())); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return errs.Wrap(err, "Failed to encode the backup manifest")
	}
	if err := os.WriteFile(filepath.Join(staging, manifestFile), data, 0600); err != nil {
		return errs.Wrap(err, "Failed to write the backup manifest")
	}

	paths := []string{staging, m.App.Path}
	for _, v := range m.Volumes {
		paths = append(paths, v.Path)
	}
	summary, err := target.Backup(ctx, restic.BackupOptions{
		Paths:    paths,
		Excludes: m.excludes,
		Tags:     []string{fmt.Sprintf("app=%d", b.ApplicationID), fmt.Sprintf("backup=%d", b.ID)},
		Progress: progress.percent(b.ID, "Copying files"),
	})
	if err != nil {
		return fmt.Errorf("failed to store the backup: %w", err)
	}

	warnings := m.warnings
	for _, file := range summary.Unreadable {
		warnings = append(warnings, "Not read: "+file)
	}
	columns := map[string]any{
		"size": summary.Size, "added": summary.Added, "warnings": toJSON(warnings), "contents": toJSON(m.inWords()),
	}
	if local == nil {
		columns["remote_snapshot"], columns["remote_url"], columns["remote_status"] = summary.SnapshotID, remote.URL, statusCompleted
	} else {
		columns["local_snapshot"] = summary.SnapshotID
		if remote != nil {
			columns["remote_status"] = statusQueued
		}
	}
	update(b, columns)
	return nil
}

func (c *contents) inWords() []string {
	words := []string{"App folder"}
	for _, db := range c.Databases {
		words = append(words, "Database of "+db.Service)
	}
	for _, v := range c.Volumes {
		words = append(words, fmt.Sprintf("%s of %s", v.Mounts[0].Path, v.Mounts[0].Service))
	}
	return words
}

// describe collects what a backup of the app has to contain.
func describe(ctx context.Context, b *repository.Backup) (*manifest, error) {
	m := &manifest{Version: manifestVersion, CreatedAt: time.Now()}
	db := repository.GetDB()
	if err := db.Where("id = ?", b.ApplicationID).First(&m.App).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the app")
	}
	if err := db.Where("application_id = ?", b.ApplicationID).First(&m.ContainerApp).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the app's container settings")
	}
	m.SettingsSaved = m.ContainerApp.SettingsSaved

	info, err := os.Lstat(m.App.Path)
	if err != nil {
		return nil, errs.Wrap(err, "Failed to read the app folder")
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", m.App.Path) // of a link, only the link would be stored
	}
	m.Owner = ownerOf(info)

	containers, err := containerapps.AppContainers(ctx, &m.App)
	if err != nil {
		return nil, err
	}
	if len(containers) == 0 {
		return nil, errNoContainers
	}
	plan, err := planContents(ctx, m.App.Path, containers, b.StopApp, dockerClient.Volume)
	if err != nil {
		return nil, err
	}
	for i, v := range plan.Volumes {
		info, err := os.Lstat(v.Path)
		if err != nil {
			return nil, errs.Wrapf(err, "Failed to read volume %s", v.Name)
		}
		plan.Volumes[i].Owner = ownerOf(info)
	}
	m.contents = *plan
	return m, nil
}

// checkSpace fails before a backup would fill the disk. It assumes that nothing can be compressed.
func checkSpace(b *repository.Backup, m *manifest, local bool) error {
	free, err := freeSpace(globals.BACKUPS_DIR)
	if err != nil {
		return nil // unknown; a full disk still makes the backup fail
	}
	var needed uint64 = reservedSpace
	for _, dir := range m.databaseDirs {
		needed += folderSize(dir) // an export is rarely larger than the database
	}
	var earlier int64
	repository.GetDB().Model(&repository.Backup{}).Where("application_id = ? AND local_snapshot <> ''", b.ApplicationID).Count(&earlier)
	if local && earlier == 0 { // later ones store only what changed
		needed += folderSize(m.App.Path)
		for _, v := range m.Volumes {
			needed += folderSize(v.Path)
		}
	}
	if free < needed {
		return fmt.Errorf("not enough disk space: the backup can need %d MB, but only %d MB are free", needed>>20, free>>20)
	}
	return nil
}

func folderSize(dir string) uint64 {
	var size uint64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // removed in the meantime
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			size += uint64(info.Size())
		}
		return nil
	})
	return size
}

// upload copies a backup to S3 when that is due. The backup on this server is complete without it.
func upload(ctx context.Context, b *repository.Backup) {
	if err := repository.GetDB().First(b, b.ID).Error; err != nil || b.RemoteStatus != statusQueued {
		return
	}
	update(b, map[string]any{"remote_status": statusRunning, "remote_error": ""})
	progress.set(b.ID, "Copying to S3")
	snapshot, url, err := copyToRemote(ctx, b)
	progress.set(b.ID, "")
	if err != nil {
		errs.Log("[backup] "+b.AppName+": copy to S3:", err)
		update(b, map[string]any{"remote_status": statusFailed, "remote_error": err.Error()})
		return
	}
	update(b, map[string]any{"remote_status": statusCompleted, "remote_snapshot": snapshot, "remote_url": url})
}

func copyToRemote(ctx context.Context, b *repository.Backup) (snapshot, url string, err error) {
	config, err := loadSettings()
	if err != nil {
		return "", "", err
	}
	if !config.S3.Enabled {
		return "", "", errors.New("S3 storage is turned off")
	}
	local, err := localRepo()
	if err != nil {
		return "", "", err
	}
	remote, err := config.remoteRepo()
	if err != nil {
		return "", "", err
	}
	if err := connect(ctx, remote, &local); err != nil {
		return "", "", err
	}
	snapshot, err = remote.CopyFrom(ctx, local, b.LocalSnapshot)
	return snapshot, remote.URL, err
}

// compose runs docker compose on an app's stack.
func compose(ctx context.Context, appPath string, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir = appPath
	if output, err := cmd.CombinedOutput(); err != nil {
		return commandError(err, string(output))
	}
	return nil
}
