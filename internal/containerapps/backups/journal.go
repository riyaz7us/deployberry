package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// While an app is restored, its current data stays next to the new one under another name. Renaming
// it back needs no extra space and works for any amount of data.
const (
	asideSuffix     = ".before-restore"
	restoringSuffix = ".restoring"
)

// journal is written to disk before a backup or restore changes an app. If the panel is stopped in
// between, its next start undoes what the journal lists.
type journal struct {
	AppID   uint     `json:"app_id"`
	AppPath string   `json:"app_path"`
	Start   []string `json:"start,omitempty"` // services that a backup stopped

	Restore  bool     `json:"restore"`
	Running  bool     `json:"running"`            // the app ran before the restore
	Replaced []string `json:"replaced,omitempty"` // folders whose previous version is kept with asideSuffix
	Done     bool     `json:"done"`               // the restore succeeded; only the previous versions are left to delete
}

func journalDir() string { return filepath.Join(globals.BACKUPS_DIR, "journal") }

func (j *journal) file() string {
	return filepath.Join(journalDir(), fmt.Sprintf("app-%d.json", j.AppID))
}

func (j *journal) save() error {
	if err := os.MkdirAll(journalDir(), 0700); err != nil {
		return errs.Wrap(err, "Failed to create the journal folder")
	}
	data, err := json.Marshal(j)
	if err != nil {
		return errs.Wrap(err, "Failed to encode the journal")
	}
	f, err := os.Create(j.file() + ".new")
	if err != nil {
		return errs.Wrap(err, "Failed to create the journal")
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errs.Wrap(err, "Failed to write the journal")
	}
	return errs.Wrap(os.Rename(j.file()+".new", j.file()), "Failed to save the journal")
}

func (j *journal) remove() error { return errs.Wrap(os.Remove(j.file()), "Failed to delete the journal") }

// replace moves a folder aside, so that a new version can take its place.
func (j *journal) replace(dir string) error {
	if _, err := os.Lstat(dir + asideSuffix); err == nil {
		return fmt.Errorf("%s is left from an earlier restore. Check whether you still need it, then delete or move it", dir+asideSuffix)
	}
	j.Replaced = append(j.Replaced, dir)
	if err := j.save(); err != nil {
		return err
	}
	return errs.Wrapf(os.Rename(dir, dir+asideSuffix), "Failed to move %s aside", dir)
}

// putBack removes the new versions and renames the previous ones back. It can be repeated.
func (j *journal) putBack() error {
	var failed []error
	for i := len(j.Replaced) - 1; i >= 0; i-- {
		dir := j.Replaced[i]
		if _, err := os.Lstat(dir + asideSuffix); err != nil {
			continue // not moved yet, or already back
		}
		if err := os.RemoveAll(dir); err != nil {
			failed = append(failed, err)
			continue
		}
		failed = append(failed, os.Rename(dir+asideSuffix, dir))
	}
	return errs.Wrap(errors.Join(failed...), "Failed to put back the previous version")
}

// rollback puts back the previous versions and starts the app if it ran.
func (j *journal) rollback(ctx context.Context) error {
	// Fails when the new folder has no valid compose file. Then none of its containers run either.
	_ = compose(ctx, j.AppPath, "stop")
	if err := j.putBack(); err != nil {
		return err // the journal stays, so that the next start tries again
	}
	args := []string{"up", "-d"}
	if !j.Running {
		args = []string{"up", "--no-start"}
	}
	if err := compose(ctx, j.AppPath, args...); err != nil {
		return fmt.Errorf("the data is back, but the app did not start: %w", errors.Join(err, j.remove()))
	}
	return j.remove()
}

// commit deletes the previous versions after a successful restore.
func (j *journal) commit() error {
	j.Done = true
	if err := j.save(); err != nil {
		return err
	}
	j.cleanUp()
	return nil
}

func (j *journal) cleanUp() {
	for _, dir := range j.Replaced {
		if err := os.RemoveAll(dir + asideSuffix); err != nil {
			errs.Log("[backup] Failed to delete "+dir+asideSuffix+":", err)
		}
	}
	if err := j.remove(); err != nil {
		errs.Log("[backup]", err)
	}
}

// recoverInterrupted finishes or undoes what was going on when the panel was stopped. The apps
// concerned stay locked until docker is available for that.
func recoverInterrupted() {
	files, _ := filepath.Glob(filepath.Join(journalDir(), "app-*.json"))
	for _, file := range files {
		data, err := os.ReadFile(file)
		j := new(journal)
		if err == nil {
			err = json.Unmarshal(data, j)
		}
		if err != nil {
			errs.Log("[backup] Failed to read the journal "+file+":", err)
			continue
		}
		unlock, err := containerapps.LockApp(j.AppID, "recovery")
		if err != nil {
			continue
		}
		go func() {
			defer unlock()
			j.recover()
		}()
	}
}

func (j *journal) recover() {
	if j.Done {
		j.cleanUp()
		return
	}
	var app repository.Application
	if err := repository.GetDB().Where("id = ?", j.AppID).First(&app).Error; err != nil {
		errs.Log("[backup] The app in "+j.AppPath+" cannot be recovered:", errs.Wrap(err, "Failed to load the app"))
		return
	}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		_, err := dockerClient.ComposeContainers(ctx)
		cancel()
		if err == nil {
			break
		}
		time.Sleep(5 * time.Second)
	}

	log.Printf("[backup] Recovering %s, because the panel was stopped during a backup or restore", app.Title)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var err error
	if j.Restore {
		err = errors.Join(j.rollback(ctx), os.RemoveAll(j.AppPath+restoringSuffix))
	} else if err = compose(ctx, j.AppPath, append([]string{"start"}, j.Start...)...); err == nil {
		err = j.remove()
	}
	if err != nil {
		errs.Log("[backup] Failed to recover "+app.Title+":", err)
	}
	_ = containerapps.RefreshStatus(&app)
}
