// Package restic runs the restic backup program, which the panel installs itself.
package restic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
)

// Repo is a restic repository: an encrypted store of snapshots.
type Repo struct {
	URL      string // a path, or s3:https://host/bucket/folder
	Password string
	Env      []string // credentials of the storage
}

// Exit codes of restic
const (
	exitPartial       = 3 // some files could not be read
	exitNoRepository  = 10
	exitWrongPassword = 12
)

var (
	ErrWrongPassword = errors.New("the repository exists, but belongs to another recovery key")
	errNoRepository  = errors.New("the repository does not exist")
)

// Summary describes a new snapshot.
type Summary struct {
	SnapshotID string
	Size       int64    // bytes of all files in it
	Added      int64    // bytes that had to be stored, after compression
	Unreadable []string // files that could not be read, and why
}

func (r Repo) environment() []string {
	env := append(os.Environ(),
		"RESTIC_REPOSITORY="+r.URL,
		"RESTIC_PASSWORD="+r.Password,
		"RESTIC_CACHE_DIR="+filepath.Join(globals.BACKUPS_DIR, "cache"),
		"RESTIC_PROGRESS_FPS=0.5",
	)
	return append(env, r.Env...)
}

// command prepares a restic call with low CPU priority. When the context ends, restic is interrupted
// and not killed, so that it can release its locks.
func (r Repo) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	program, err := binary(ctx)
	if err != nil {
		return nil, err
	}
	args = append([]string{"-n", "10", program, "--retry-lock", "5m"}, args...)
	cmd := exec.CommandContext(ctx, "nice", args...)
	cmd.Env = r.environment()
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 30 * time.Second
	return cmd, nil
}

// run executes restic and passes each line of its output, and of its errors, to the functions.
func run(cmd *exec.Cmd, onLine, onErrorLine func([]byte)) error {
	var stderr tail
	ignore := func([]byte) {}
	if onLine == nil {
		onLine = ignore
	}
	if onErrorLine == nil {
		onErrorLine = ignore
	}
	lines, errorLines := &lineWriter{onLine: onLine}, &lineWriter{onLine: onErrorLine}
	cmd.Stdout = lines
	cmd.Stderr = io.MultiWriter(&stderr, errorLines)
	err := cmd.Run()
	lines.flush()
	errorLines.flush()
	return resticError(err, stderr.String())
}

func resticError(err error, stderr string) error {
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case exitNoRepository:
			return errNoRepository
		case exitWrongPassword:
			return ErrWrongPassword
		}
	}
	if message := readableError(stderr); message != "" {
		return fmt.Errorf("%s: %w", message, err)
	}
	return err
}

// readableError extracts the messages from restic's error output, which is JSON with --json.
func readableError(stderr string) string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		var message struct {
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(line), &message) == nil && message.Message != "" {
			line = message.Message
		}
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// Ensure creates the repository unless it exists. With like, both split files in the same way, so
// that copying between them stores nothing twice.
func (r Repo) Ensure(ctx context.Context, like *Repo) error {
	cmd, err := r.command(ctx, "cat", "config")
	if err != nil {
		return err
	}
	if err := run(cmd, nil, nil); !errors.Is(err, errNoRepository) {
		return err
	}

	args := []string{"init"}
	if like != nil {
		args = append(args, "--from-repo", like.URL, "--copy-chunker-params")
	}
	if cmd, err = r.command(ctx, args...); err != nil {
		return err
	}
	if like != nil {
		cmd.Env = append(cmd.Env, "RESTIC_FROM_PASSWORD="+like.Password)
	}
	return run(cmd, nil, nil)
}

// BackupOptions says what goes into a snapshot.
type BackupOptions struct {
	Paths    []string
	Excludes []string // absolute paths
	Tags     []string
	Progress func(percent int)
}

// Backup stores a snapshot. Files that cannot be read are left out and listed in the summary.
func (r Repo) Backup(ctx context.Context, o BackupOptions) (Summary, error) {
	// A fixed host name, so that restic finds the previous snapshot also after the server was renamed
	args := []string{"backup", "--json", "--host", "deployberry"}
	for _, tag := range o.Tags {
		args = append(args, "--tag", tag)
	}
	for _, path := range o.Excludes {
		args = append(args, "--exclude", escapePattern(path))
	}
	args = append(append(args, "--"), o.Paths...)
	cmd, err := r.command(ctx, args...)
	if err != nil {
		return Summary{}, err
	}

	var summary Summary
	unreadable := func(line []byte) {
		var m struct {
			Type  string `json:"message_type"`
			Item  string `json:"item"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &m) == nil && m.Type == "error" && len(summary.Unreadable) < 20 {
			summary.Unreadable = append(summary.Unreadable, m.Item+": "+m.Error.Message)
		}
	}
	err = run(cmd, func(line []byte) {
		var m struct {
			Type     string  `json:"message_type"`
			Percent  float64 `json:"percent_done"`
			Snapshot string  `json:"snapshot_id"`
			Size     int64   `json:"total_bytes_processed"`
			Added    int64   `json:"data_added_packed"`
		}
		if json.Unmarshal(line, &m) != nil {
			return
		}
		switch m.Type {
		case "status":
			if o.Progress != nil {
				o.Progress(int(m.Percent * 100))
			}
		case "summary":
			summary.SnapshotID, summary.Size, summary.Added = m.Snapshot, m.Size, m.Added
		}
	}, unreadable)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == exitPartial && summary.SnapshotID != "" {
		return summary, nil
	}
	if err == nil && summary.SnapshotID == "" {
		err = errors.New("restic did not report a snapshot")
	}
	return summary, err
}

// CopyFrom copies a snapshot from another repository and returns its ID in this one. A snapshot that
// was copied before is not stored again.
func (r Repo) CopyFrom(ctx context.Context, from Repo, snapshotID string) (string, error) {
	cmd, err := r.command(ctx, "copy", "--from-repo", from.URL, snapshotID)
	if err != nil {
		return "", err
	}
	cmd.Env = append(cmd.Env, "RESTIC_FROM_PASSWORD="+from.Password)
	if err := run(cmd, nil, nil); err != nil {
		return "", err
	}

	if cmd, err = r.command(ctx, "snapshots", "--json"); err != nil {
		return "", err
	}
	var output bytes.Buffer
	if err := run(cmd, func(line []byte) { output.Write(line) }, nil); err != nil {
		return "", err
	}
	var snapshots []struct {
		ID       string `json:"id"`
		Original string `json:"original"`
	}
	if err := json.Unmarshal(output.Bytes(), &snapshots); err != nil {
		return "", err
	}
	for _, s := range snapshots {
		if s.Original == snapshotID {
			return s.ID, nil
		}
	}
	return "", errors.New("the copied snapshot was not found")
}

// Restore writes the contents of a folder in the snapshot to target. Owners and modes are restored,
// except those of the folder itself.
func (r Repo) Restore(ctx context.Context, snapshotID, folder, target string, progress func(percent int)) error {
	cmd, err := r.command(ctx, "restore", "--json", snapshotID+":"+folder, "--target", target)
	if err != nil {
		return err
	}
	return run(cmd, func(line []byte) {
		var m struct {
			Type    string  `json:"message_type"`
			Percent float64 `json:"percent_done"`
		}
		if progress != nil && json.Unmarshal(line, &m) == nil && m.Type == "status" {
			progress(int(m.Percent * 100))
		}
	}, nil)
}

// Dump writes one file of the snapshot to w.
func (r Repo) Dump(ctx context.Context, snapshotID, file string, w io.Writer) error {
	return r.dump(ctx, w, "dump", snapshotID, file)
}

// DumpTar writes the whole snapshot to w as a tar archive.
func (r Repo) DumpTar(ctx context.Context, snapshotID string, w io.Writer) error {
	return r.dump(ctx, w, "dump", "--archive", "tar", snapshotID, "/")
}

func (r Repo) dump(ctx context.Context, w io.Writer, args ...string) error {
	cmd, err := r.command(ctx, args...)
	if err != nil {
		return err
	}
	var stderr tail
	cmd.Stdout, cmd.Stderr = w, &stderr
	return resticError(cmd.Run(), stderr.String())
}

// Forget deletes snapshots and the data that no other snapshot uses. One that is already gone is not
// an error.
func (r Repo) Forget(ctx context.Context, snapshotIDs ...string) error {
	// After a crash, restic's lock stays and blocks deleting. This removes only locks of dead processes.
	cmd, err := r.command(ctx, "unlock")
	if err != nil {
		return err
	}
	if err := run(cmd, nil, nil); err != nil {
		return err
	}
	for _, id := range snapshotIDs {
		if cmd, err = r.command(ctx, "forget", id); err != nil {
			return err
		}
		if err := run(cmd, nil, nil); err != nil && !strings.Contains(err.Error(), "no matching ID found") {
			return err
		}
	}
	if cmd, err = r.command(ctx, "prune"); err != nil {
		return err
	}
	return run(cmd, nil, nil)
}

// escapePattern makes an exclude pattern match a path literally.
func escapePattern(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

// tail keeps the end of what is written to it.
type tail struct{ data []byte }

func (t *tail) Write(p []byte) (int, error) {
	const limit = 4 << 10
	t.data = append(t.data, p...)
	if len(t.data) > limit {
		t.data = append([]byte(nil), t.data[len(t.data)-limit:]...)
	}
	return len(p), nil
}

func (t *tail) String() string { return string(t.data) }

// lineWriter passes complete lines to onLine.
type lineWriter struct {
	onLine  func([]byte)
	pending []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.pending = append(w.pending, p...)
	for {
		i := bytes.IndexByte(w.pending, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.onLine(w.pending[:i])
		w.pending = w.pending[i+1:]
	}
}

func (w *lineWriter) flush() {
	if len(w.pending) > 0 {
		w.onLine(w.pending)
		w.pending = nil
	}
}
