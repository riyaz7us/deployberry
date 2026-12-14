package backups

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

func TestParseCron(t *testing.T) {
	for _, spec := range []string{"0 3 * * *", "*/15 * * * *", "0,30 8-18 * * MON-FRI", "0 0 29 2 *", " 5  4 1 * * "} {
		if _, err := parseCron(spec); err != nil {
			t.Errorf("%q: %v", spec, err)
		}
	}
	for _, spec := range []string{
		"", "0 3 * *", "60 3 * * *", "@daily", "@every 1s", "TZ=0", "CRON_TZ=UTC 0 3 * * *", "0 0 3 * * *",
		"* * * * *", "*/10 * * * *", "0,5 3 * * *", "55,0 * * * *", // too close together
		"0 0 30 2 *", // never
	} {
		if _, err := parseCron(spec); err == nil {
			t.Errorf("%q was accepted", spec)
		}
	}
}

// daysAgo returns times at noon, so that the time zone of the tests does not matter.
func daysAgo(days ...int) []time.Time {
	today := time.Date(2026, 7, 15, 12, 0, 0, 0, time.Local) // a Wednesday
	times := make([]time.Time, len(days))
	for i, d := range days {
		times[i] = today.AddDate(0, 0, -d)
	}
	return times
}

func keptDays(days []int, r repository.Retention) []int {
	kept := []int{}
	for i, keep := range selectKept(daysAgo(days...), r) {
		if keep {
			kept = append(kept, days[i])
		}
	}
	return kept
}

func TestSelectKept(t *testing.T) {
	var daily []int
	for d := range 100 {
		daily = append(daily, d)
	}
	cases := map[string]struct {
		days []int
		r    repository.Retention
		want []int
	}{
		"latest":                        {daily, repository.Retention{Last: 3}, []int{0, 1, 2}},
		"weekly keeps each week's last": {daily, repository.Retention{Weekly: 3}, []int{0, 3, 10}},   // Wednesday, then Sundays
		"monthly":                       {daily, repository.Retention{Monthly: 3}, []int{0, 15, 45}}, // July 15, June 30, May 31
		"rules add up":                  {daily, repository.Retention{Last: 2, Monthly: 2}, []int{0, 1, 15}},
		"gaps do not count":             {[]int{0, 40, 80}, repository.Retention{Daily: 2}, []int{0, 40}},
		"fewer than allowed":            {[]int{0, 1}, repository.Retention{Last: 10, Monthly: 5}, []int{0, 1}},
		"never deletes everything":      {[]int{50, 60}, repository.Retention{}, []int{50}},
		"none":                          {nil, repository.Retention{Last: 1}, []int{}},
	}
	for name, tc := range cases {
		if got := keptDays(tc.days, tc.r); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}

	// Several on one day: only the newest counts as the daily one
	noon := daysAgo(0)[0]
	times := []time.Time{noon, noon.Add(-time.Hour), noon.Add(-2 * time.Hour), noon.AddDate(0, 0, -1)}
	if got := selectKept(times, repository.Retention{Daily: 2}); !reflect.DeepEqual(got, []bool{true, false, false, true}) {
		t.Errorf("hourly backups: %v", got)
	}
}

func TestCheckRetention(t *testing.T) {
	for _, r := range []repository.Retention{{}, {Last: -1, Daily: 5}, {Last: 1001}} {
		if checkRetention(r) == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	if err := checkRetention(repository.Retention{Monthly: 1}); err != nil {
		t.Error(err)
	}
}

func TestSelectExpired(t *testing.T) {
	const url = "s3:here"
	// One backup a day, the newest with the highest number. Each option describes one of them.
	build := func(options ...string) []*repository.Backup {
		backups := make([]*repository.Backup, len(options))
		for i, option := range options {
			b := &repository.Backup{ID: uint(len(options) - i), Status: statusCompleted, CreatedAt: daysAgo(i)[0]}
			if strings.Contains(option, "L") {
				b.LocalSnapshot = "l"
			}
			switch {
			case strings.Contains(option, "R"):
				b.RemoteSnapshot, b.RemoteURL, b.RemoteStatus = "r", url, statusCompleted
			case strings.Contains(option, "O"): // in another S3 storage
				b.RemoteSnapshot, b.RemoteURL, b.RemoteStatus = "r", "s3:old", statusCompleted
			case strings.Contains(option, "F"):
				b.RemoteStatus = statusFailed
			}
			if strings.Contains(option, "!") {
				b.RestoreStatus = statusQueued
			}
			backups[i] = b
		}
		return backups
	}
	ids := func(backups []*repository.Backup) []uint {
		result := []uint{}
		for _, b := range backups {
			result = append(result, b.ID)
		}
		return result
	}
	s := &repository.BackupSchedule{KeepLocal: repository.Retention{Last: 1}, KeepRemote: repository.Retention{Last: 3}}

	cases := map[string]struct {
		backups       []*repository.Backup
		uploads       bool
		local, remote []uint
	}{
		"server only":                         {build("L", "L", "L"), false, []uint{2, 1}, []uint{}},
		"each place by its own rule":          {build("LR", "LR", "LR", "LR"), true, []uint{3, 2, 1}, []uint{1}},
		"not yet on S3 stays":                 {build("LF", "LF", "LR"), true, []uint{1}, []uint{}},
		"failed copies do not pile up":        {build("LF", "LF", "LF", "LF", "LF"), true, []uint{2, 1}, []uint{}},
		"S3 turned off, waiting for nothing":  {build("L", "LF"), false, []uint{1}, []uint{}},
		"never meant for S3":                  {build("LR", "L"), true, []uint{1}, []uint{}},
		"about to be restored":                {build("LR", "LR!", "LR", "LR!"), true, []uint{2}, []uint{}},
		"other S3 storage is left alone":      {build("R", "R", "R", "O", "O"), true, []uint{}, []uint{}},
		"S3 only":                             {build("R", "R", "R", "R", "R"), true, []uint{}, []uint{2, 1}},
		"server copies from before S3 only":   {build("R", "L", "L"), true, []uint{1}, []uint{}},
		"a single backup is never deleted":    {build("L"), true, []uint{}, []uint{}},
		"backups without any data are no use": {build("", "L", "L"), false, []uint{1}, []uint{}},
	}
	for name, tc := range cases {
		remoteURL := ""
		if tc.uploads {
			remoteURL = url
		}
		local, remote := selectExpired(tc.backups, s, tc.uploads, remoteURL)
		if !reflect.DeepEqual(ids(local), tc.local) || !reflect.DeepEqual(ids(remote), tc.remote) {
			t.Errorf("%s: got %v on the server and %v on S3, want %v and %v", name, ids(local), ids(remote), tc.local, tc.remote)
		}
	}
}
