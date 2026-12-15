package backups

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/restic"
)

// queueRestore starts a restore in the background. With safetyBackup, the current state is backed up
// first, and nothing is changed if that fails.
func queueRestore(b *repository.Backup, safetyBackup bool) {
	update(b, map[string]any{"restore_status": statusQueued, "restore_error": ""})
	runJob(func(ctx context.Context) {
		var safety *repository.Backup
		unlock, err := containerapps.WaitLockApp(ctx, b.ApplicationID, "restore")
		if err == nil {
			update(b, map[string]any{"restore_status": statusRunning})
			safety, err = restoreLocked(ctx, b, safetyBackup)
			unlock()
		}
		progress.set(b.ID, "")
		if err != nil {
			errs.Log("[backup] Restore of "+b.AppName+":", err)
			update(b, map[string]any{"restore_status": statusFailed, "restore_error": err.Error()})
		} else {
			update(b, map[string]any{"restore_status": statusCompleted, "restored_at": time.Now()})
		}
		if safety != nil {
			upload(ctx, safety)
		}
	})
}

func restoreLocked(ctx context.Context, b *repository.Backup, safetyBackup bool) (safety *repository.Backup, err error) {
	var app repository.Application
	if err := repository.GetDB().Where("id = ?", b.ApplicationID).First(&app).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to load the app")
	}
	repo, snapshot, err := stored(b)
	if err != nil {
		return nil, err
	}
	if safetyBackup {
		progress.set(b.ID, "Backing up the current state")
		if safety, err = newRecord(app, triggerBeforeRestore, false); err != nil {
			return nil, err
		}
		if err := create(ctx, safety); err != nil {
			return nil, fmt.Errorf("nothing was changed, because the current state could not be backed up: %w", err)
		}
	}

	err = restore(ctx, b, &app, repo, snapshot)
	if refreshErr := containerapps.RefreshStatus(&app); refreshErr != nil {
		errs.Log("[backup] "+app.Title+":", refreshErr)
	}
	return safety, err
}

// stored returns where a backup can be read from. This server is preferred to S3.
func stored(b *repository.Backup) (restic.Repo, string, error) {
	if b.LocalSnapshot != "" {
		repo, err := localRepo()
		return repo, b.LocalSnapshot, err
	}
	if b.RemoteSnapshot == "" {
		return restic.Repo{}, "", errors.New("the backup has no data")
	}
	config, err := loadSettings()
	if err != nil {
		return restic.Repo{}, "", err
	}
	repo, err := config.remoteRepo()
	if err == nil && repo.URL != b.RemoteURL {
		err = errors.New("the backup is in an S3 storage that is no longer set up: " + b.RemoteURL)
	}
	return repo, b.RemoteSnapshot, err
}

func readManifest(ctx context.Context, repo restic.Repo, snapshot string, app *repository.Application) (*manifest, error) {
	var data bytes.Buffer
	if err := repo.Dump(ctx, snapshot, filepath.Join(stagingDir(app.ID), manifestFile), &data); err != nil {
		return nil, fmt.Errorf("failed to read the backup: %w", err)
	}
	m := new(manifest)
	if err := json.Unmarshal(data.Bytes(), m); err != nil {
		return nil, errs.Wrap(err, "Failed to decode the backup manifest")
	}
	if m.Version != manifestVersion {
		return nil, fmt.Errorf("the backup was made by another version of the panel (format %d)", m.Version)
	}
	if m.App.Path != app.Path {
		return nil, fmt.Errorf("the backup is of an app in %s", m.App.Path)
	}
	return m, nil
}

// restore replaces the app's folder, volumes and databases by those of the snapshot. If it fails,
// everything is as before.
func restore(ctx context.Context, b *repository.Backup, app *repository.Application, repo restic.Repo, snapshot string) (err error) {
	progress.set(b.ID, "Reading the backup")
	m, err := readManifest(ctx, repo, snapshot, app)
	if err != nil {
		return err
	}
	current, err := containerapps.AppContainers(ctx, app)
	if err != nil {
		return err
	}
	running := slices.ContainsFunc(current, func(c *docker.Container) bool {
		return c.State.Status == "running" || c.State.Status == "restarting"
	})
	dirs := []string{filepath.Dir(app.Path)}
	for _, v := range m.Volumes {
		dirs = append(dirs, v.Path)
	}
	for _, dir := range dirs {
		if free, err := freeSpace(dir); err == nil && free < uint64(b.Size)+reservedSpace {
			return fmt.Errorf("not enough disk space: the backup has %d MB, but only %d MB are free", b.Size>>20, free>>20)
		}
	}

	// The app still runs while its folder is unpacked, which also shows whether the backup is readable
	incoming := app.Path + restoringSuffix
	if err := os.RemoveAll(incoming); err != nil {
		return errs.Wrapf(err, "Failed to clear %s", incoming)
	}
	defer os.RemoveAll(incoming)
	if err := os.Mkdir(incoming, 0700); err != nil {
		return errs.Wrapf(err, "Failed to create %s", incoming)
	}
	if err := repo.Restore(ctx, snapshot, app.Path, incoming, progress.percent(b.ID, "Restoring the app's folder")); err != nil {
		return fmt.Errorf("failed to restore the app's folder: %w", err)
	}
	if err := m.Owner.apply(incoming); err != nil {
		return err
	}

	j := &journal{AppID: app.ID, AppPath: app.Path, Restore: true, Running: running}
	if err := j.save(); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		progress.set(b.ID, "Putting back the previous state")
		// Also after a timeout
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
		defer cancel()
		if rollbackErr := j.rollback(rollbackCtx); rollbackErr != nil {
			err = fmt.Errorf("%w\nThe previous state could not be put back completely: %w", err, rollbackErr)
		} else {
			err = fmt.Errorf("%w\nThe previous state was put back", err)
		}
	}()

	if len(current) > 0 {
		progress.set(b.ID, "Stopping the app")
		if err := compose(ctx, app.Path, "stop"); err != nil {
			return fmt.Errorf("failed to stop the app: %w", err)
		}
	}
	if err := j.replace(app.Path); err != nil {
		return err
	}
	if err := os.Rename(incoming, app.Path); err != nil {
		return errs.Wrap(err, "Failed to move the restored folder into place")
	}

	// The containers are created but not started, to find out where their volumes are
	progress.set(b.ID, "Creating the containers")
	up := []string{"up", "--no-start", "--build", "--force-recreate"}
	if m.ContainerApp.ProjectName != "" {
		up = append(up, "--remove-orphans") // without a name of its own, the app may share its project
	}
	if err := compose(ctx, app.Path, up...); err != nil {
		return fmt.Errorf("failed to create the containers: %w", err)
	}
	created, err := containerapps.AppContainers(ctx, app)
	if err != nil {
		return err
	}

	for _, v := range m.Volumes {
		target, err := findVolume(created, v.Mounts)
		if err != nil {
			return err
		}
		if err := j.replace(target); err != nil {
			return err
		}
		if err := os.Mkdir(target, 0700); err != nil {
			return errs.Wrapf(err, "Failed to create the volume folder %s", target)
		}
		step := fmt.Sprintf("Restoring %s of %s", v.Mounts[0].Path, v.Mounts[0].Service)
		if err := repo.Restore(ctx, snapshot, v.Path, target, progress.percent(b.ID, step)); err != nil {
			return fmt.Errorf("failed to restore volume %s: %w", v.Name, err)
		}
		if err := v.Owner.apply(target); err != nil {
			return err
		}
	}
	for _, db := range m.Databases {
		if err := restoreDatabase(ctx, b, app, db, created, j, repo, snapshot); err != nil {
			return err
		}
	}

	if running {
		progress.set(b.ID, "Starting the app")
		err = compose(ctx, app.Path, "up", "-d")
	} else {
		err = compose(ctx, app.Path, "stop") // the databases were started
	}
	if err != nil {
		return fmt.Errorf("the restored app did not start: %w", err)
	}
	if err := restoreRecords(app, m); err != nil {
		return err
	}
	return j.commit()
}

// restoreDatabase lets the database set itself up again without data, and loads the export into it.
func restoreDatabase(ctx context.Context, b *repository.Backup, app *repository.Application, db database,
	created []*docker.Container, j *journal, repo restic.Repo, snapshot string) error {
	i := slices.IndexFunc(created, func(c *docker.Container) bool { return c.Config.Labels[docker.LabelService] == db.Service })
	if i < 0 {
		return fmt.Errorf("the app has no service %s", db.Service)
	}
	db.containerID = created[i].ID

	for _, point := range db.Data {
		target, err := findVolume(created, []mountPoint{point})
		if err != nil {
			return err
		}
		if slices.Contains(j.Replaced, target) {
			continue
		}
		info, err := os.Lstat(target)
		if err != nil {
			return errs.Wrapf(err, "Failed to read the volume folder %s", target)
		}
		if err := j.replace(target); err != nil {
			return err
		}
		if err := os.Mkdir(target, 0700); err != nil {
			return errs.Wrapf(err, "Failed to create the volume folder %s", target)
		}
		if err := ownerOf(info).apply(target); err != nil {
			return err
		}
	}

	progress.set(b.ID, "Starting the database of "+db.Service)
	if err := compose(ctx, app.Path, "up", "-d", "--no-deps", "--no-recreate", db.Service); err != nil {
		return fmt.Errorf("failed to start the database of %s: %w", db.Service, err)
	}
	stopped := func() bool {
		c, err := dockerClient.Inspect(ctx, db.containerID)
		return err == nil && (c.State.Status == "exited" || c.State.Status == "dead" || c.RestartCount > 2)
	}
	if err := waitForDatabase(ctx, db, stopped); err != nil {
		return err
	}
	progress.set(b.ID, "Importing the database of "+db.Service)
	return importDatabase(ctx, db, func(w io.Writer) error {
		return repo.Dump(ctx, snapshot, filepath.Join(stagingDir(app.ID), databasesDir, db.fileName()), w)
	})
}

// findVolume returns where the volume is that is mounted at one of these points.
func findVolume(containers []*docker.Container, points []mountPoint) (string, error) {
	for _, point := range points {
		for _, c := range containers {
			if c.Config.Labels[docker.LabelService] != point.Service {
				continue
			}
			for _, m := range c.Mounts {
				if m.Type == "volume" && m.Destination == point.Path && m.Source != "" {
					return m.Source, nil
				}
			}
		}
	}
	return "", fmt.Errorf("the app has no volume for %s of %s", points[0].Path, points[0].Service)
}

func (o ownership) apply(path string) error {
	// In this order: chown can reset mode bits
	return errs.Wrapf(errors.Join(os.Lchown(path, o.UID, o.GID), os.Chmod(path, o.Mode)), "Failed to set the owner of %s", path)
}

// restoreRecords puts back the settings that the next update of the app uses.
func restoreRecords(app *repository.Application, m *manifest) error {
	db := repository.GetDB()
	if err := db.Model(&repository.Application{}).Where("id = ?", app.ID).Updates(map[string]any{
		"variables": m.App.Variables, "deploy_method": m.App.DeployMethod, "version": m.App.Version,
	}).Error; err != nil {
		return errs.Wrap(err, "Failed to restore the app's settings")
	}
	return errs.Wrap(db.Model(&repository.ContainerApp{}).Where("application_id = ?", app.ID).Updates(map[string]any{
		"compose_file": m.ContainerApp.ComposeFile, "container_name": m.ContainerApp.ContainerName,
		"git_repo": m.ContainerApp.GitRepo, "git_branch": m.ContainerApp.GitBranch, "settings_saved": m.SettingsSaved,
	}).Error, "Failed to restore the app's container settings")
}
