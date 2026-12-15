package backups

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// keepFailed is how many failed scheduled backups stay in the list of an app. They hold no data.
const keepFailed = 5

func checkRetention(r repository.Retention) error {
	total := 0
	for _, n := range []int{r.Last, r.Daily, r.Weekly, r.Monthly} {
		if n < 0 || n > 1000 {
			return errors.New("numbers of backups to keep must be between 0 and 1000")
		}
		total += n
	}
	if total == 0 {
		return errors.New("at least one backup has to be kept")
	}
	return nil
}

// selectKept returns which backups to keep, given their times with the newest first. Each rule keeps
// the newest backup of that many periods that have any, so gaps do not use up the number. The newest
// of all is always kept.
func selectKept(times []time.Time, r repository.Retention) []bool {
	kept := make([]bool, len(times))
	rules := []struct {
		count  int
		period func(i int, t time.Time) string
	}{
		{max(r.Last, 1), func(i int, _ time.Time) string { return fmt.Sprint(i) }},
		{r.Daily, func(_ int, t time.Time) string { return t.Format("2006-01-02") }},
		{r.Weekly, func(_ int, t time.Time) string { year, week := t.ISOWeek(); return fmt.Sprint(year, "-", week) }},
		{r.Monthly, func(_ int, t time.Time) string { return t.Format("2006-01") }},
	}
	for _, rule := range rules {
		left, last := rule.count, ""
		for i, t := range times {
			if left == 0 {
				break
			}
			if period := rule.period(i, t.Local()); period != last {
				kept[i], last = true, period
				left--
			}
		}
	}
	return kept
}

// selectExpired returns the scheduled backups of an app whose copy on this server and whose copy on
// S3 are no longer needed. The backups are sorted with the newest first. remoteURL is the S3 storage
// in use; copies elsewhere are left alone.
func selectExpired(backups []*repository.Backup, s *repository.BackupSchedule, uploads bool, remoteURL string) (local, remote []*repository.Backup) {
	expired := func(candidates []*repository.Backup, r repository.Retention) map[uint]bool {
		times := make([]time.Time, len(candidates))
		for i, b := range candidates {
			times[i] = b.CreatedAt
		}
		result := make(map[uint]bool)
		for i, keep := range selectKept(times, r) {
			if !keep {
				result[candidates[i].ID] = true
			}
		}
		return result
	}

	var onServer, onS3 []*repository.Backup
	for _, b := range backups {
		if b.LocalSnapshot != "" {
			onServer = append(onServer, b)
		}
		waiting := uploads && b.RemoteSnapshot == "" && b.RemoteStatus != ""
		if waiting || (b.RemoteSnapshot != "" && b.RemoteURL == remoteURL) {
			onS3 = append(onS3, b)
		}
	}
	expiredOnServer, expiredOnS3 := expired(onServer, s.KeepLocal), expired(onS3, s.KeepRemote)

	for _, b := range onServer {
		// One that S3 should have, but does not yet, stays here until it was copied
		neededForS3 := uploads && b.RemoteSnapshot == "" && b.RemoteStatus != "" && !expiredOnS3[b.ID]
		if expiredOnServer[b.ID] && !neededForS3 && !inUse(b) {
			local = append(local, b)
		}
	}
	for _, b := range onS3 {
		if expiredOnS3[b.ID] && b.RemoteSnapshot != "" && !inUse(b) {
			remote = append(remote, b)
		}
	}
	return local, remote
}

func inUse(b *repository.Backup) bool {
	return isActive(b.Status) || isActive(b.RemoteStatus) || isActive(b.RestoreStatus)
}

// applyRetention deletes the app's scheduled backups that its schedule no longer keeps. It runs only
// after a successful backup, so that failures never use up the good ones.
func applyRetention(ctx context.Context, b *repository.Backup) {
	progress.set(b.ID, "Deleting old backups")
	err := deleteExpired(ctx, b.ApplicationID)
	progress.set(b.ID, "")
	if err != nil {
		errs.Log(fmt.Sprintf("[backup] %s: deleting old backups:", b.AppName), err)
		warnings := append(fromJSON(b.Warnings), "Old backups could not be deleted: "+err.Error())
		update(b, map[string]any{"warnings": toJSON(warnings)})
	}
	changes.Notify()
}

func deleteExpired(ctx context.Context, appID uint) error {
	s, err := findSchedule(appID)
	if err != nil || s.ID == 0 {
		return err // without a schedule, nothing says how many to keep
	}
	config, err := loadSettings()
	if err != nil {
		return err
	}
	db := repository.GetDB()
	var backups []*repository.Backup
	if err := db.Where("application_id = ? AND trigger = ? AND status = ?", appID, triggerScheduled, statusCompleted).
		Order("id DESC").Find(&backups).Error; err != nil {
		return errs.Wrap(err, "Failed to load the scheduled backups")
	}

	remoteRepo, remoteErr := config.remoteRepo()
	remoteURL := ""
	if remoteErr == nil && config.S3.Enabled {
		remoteURL = remoteRepo.URL
	}
	local, remote := selectExpired(backups, s, config.S3.Enabled, remoteURL)

	var errs []error
	if len(local) > 0 {
		repo, err := localRepo()
		if err == nil {
			err = repo.Forget(ctx, snapshots(local, func(b *repository.Backup) string { return b.LocalSnapshot })...)
		}
		if err != nil {
			errs = append(errs, err)
		} else {
			clearColumns(local, map[string]any{"local_snapshot": ""})
		}
	}
	if len(remote) > 0 {
		err := connect(ctx, remoteRepo, nil)
		if err == nil {
			err = remoteRepo.Forget(ctx, snapshots(remote, func(b *repository.Backup) string { return b.RemoteSnapshot })...)
		}
		if err != nil {
			errs = append(errs, err)
		} else {
			clearColumns(remote, map[string]any{"remote_snapshot": "", "remote_url": "", "remote_status": ""})
		}
	}

	// Records without data
	for _, b := range append(local, remote...) {
		errs = append(errs, db.Where("id = ? AND local_snapshot = '' AND remote_snapshot = ''", b.ID).Delete(&repository.Backup{}).Error)
	}
	var failed []uint
	errs = append(errs, db.Model(&repository.Backup{}).
		Where("application_id = ? AND trigger = ? AND status = ? AND local_snapshot = '' AND remote_snapshot = ''", appID, triggerScheduled, statusFailed).
		Order("id DESC").Offset(keepFailed).Limit(1000).Pluck("id", &failed).Error)
	if len(failed) > 0 {
		errs = append(errs, db.Delete(&repository.Backup{}, failed).Error)
	}
	return errors.Join(errs...)
}

func snapshots(backups []*repository.Backup, id func(*repository.Backup) string) []string {
	ids := make([]string, len(backups))
	for i, b := range backups {
		ids[i] = id(b)
	}
	return ids
}

func clearColumns(backups []*repository.Backup, columns map[string]any) {
	for _, b := range backups {
		if err := repository.GetDB().Model(b).Updates(columns).Error; err != nil {
			errs.Log(fmt.Sprintf("[backup] Failed to update the record of backup %d:", b.ID), err)
		}
	}
}
