package containerapps

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

// Statuses of a container app. All but the first two follow from the state of its containers.
const (
	StatusInstalling = "installing"
	StatusFailed     = "failed" // the installation failed
	StatusRunning    = "running"
	StatusStarting   = "starting"   // running, but a healthcheck has not passed yet
	StatusDegraded   = "degraded"   // only part of the app runs, or a healthcheck fails
	StatusRestarting = "restarting" // crashes again and again
	StatusCrashed    = "crashed"    // stopped by an error
	StatusStopped    = "stopped"
	StatusUnknown    = "unknown" // docker is not reachable
)

const (
	dockerTimeout = 15 * time.Second
	// A container that was restarted after a crash counts as running only when it stays up this long.
	// Otherwise the status of a crashing app would alternate with every attempt.
	stableAfter = 10 * time.Second
	// Events that arrive together, as when a stack starts, lead to one check.
	eventDelay = 300 * time.Millisecond
	// Safety net for anything that events do not report.
	resyncInterval = 5 * time.Minute
	maxRetryDelay  = 30 * time.Second
)

var dockerClient = docker.New()

// ContainerStatus describes one container of an app.
type ContainerStatus struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Service   string     `json:"service"`
	Image     string     `json:"image"`
	State     string     `json:"state"`            // docker's state, such as running or exited
	Health    string     `json:"health,omitempty"` // starting, healthy or unhealthy
	ExitCode  *int       `json:"exit_code,omitempty"`
	OOMKilled bool       `json:"oom_killed,omitempty"`
	Restarts  int        `json:"restarts"`
	StartedAt *time.Time `json:"started_at,omitempty"`

	MemoryLimit int64 `json:"memory_limit,omitempty"` // bytes
}

func containerStatus(c *docker.Container) ContainerStatus {
	status := ContainerStatus{
		ID:        c.ID,
		Name:      strings.TrimPrefix(c.Name, "/"),
		Service:   c.Config.Labels[docker.LabelService],
		Image:     c.Config.Image,
		State:     c.State.Status,
		OOMKilled: c.State.OOMKilled,
		Restarts:  c.RestartCount,

		MemoryLimit: c.HostConfig.Memory,
	}
	switch c.State.Status {
	case "running", "paused":
		status.Health = c.State.HealthStatus()
		started := c.State.StartedAt
		status.StartedAt = &started
	case "exited", "dead", "restarting":
		code := c.State.ExitCode
		status.ExitCode = &code
	}
	return status
}

// appStatus derives an app's status from its containers. A recheck above zero means that the status
// can change after that time without another event.
func appStatus(containers []*docker.Container, now time.Time) (status string, recheck time.Duration) {
	var up, down, starting, unhealthy, restarting, crashed int
	for _, c := range containers {
		policy := c.HostConfig.RestartPolicy.Name
		restartable := policy == "always" || policy == "unless-stopped"

		switch c.State.Status {
		case "running":
			if uptime := now.Sub(c.State.StartedAt); c.RestartCount > 0 && uptime < stableAfter {
				restarting++
				if wait := stableAfter - uptime; recheck == 0 || wait < recheck {
					recheck = wait
				}
				continue
			}
			up++
			switch c.State.HealthStatus() {
			case "starting":
				starting++
			case "unhealthy":
				unhealthy++
			}
		case "restarting":
			restarting++
		case "exited", "dead":
			switch {
			case c.State.OOMKilled:
				crashed++
			case restartable:
				down++ // docker restarts these after a crash, so someone stopped it
			case c.State.ExitCode == 0:
				// A task that is done, such as a migration. It matters only when nothing else exists.
			case c.State.ExitCode == 137 || c.State.ExitCode == 143 || c.State.ExitCode == 130:
				down++ // ended by the signals that "docker stop" and Ctrl+C send
			default:
				crashed++
			}
		default: // created, paused, removing
			down++
		}
	}

	switch {
	case restarting > 0 && up == 0:
		return StatusRestarting, recheck
	case up == 0 && crashed > 0:
		return StatusCrashed, recheck
	case up == 0:
		return StatusStopped, recheck
	case restarting+crashed+down+unhealthy > 0:
		return StatusDegraded, recheck
	case starting > 0:
		return StatusStarting, recheck
	}
	return StatusRunning, recheck
}

// ownsContainer reports whether compose created a container with these labels for the app.
func ownsContainer(app *repository.Application, projectName string, labels map[string]string) bool {
	if projectName != "" {
		return labels[docker.LabelProject] == projectName
	}
	return filepath.Clean(labels[docker.LabelWorkingDir]) == filepath.Clean(app.Path)
}

// inspectApp returns the details of an app's containers, sorted by service.
func inspectApp(ctx context.Context, app *repository.Application, projectName string, all []docker.ContainerSummary) ([]*docker.Container, error) {
	var result []*docker.Container
	for _, summary := range all {
		if !ownsContainer(app, projectName, summary.Labels) {
			continue
		}
		c, err := dockerClient.Inspect(ctx, summary.ID)
		if errors.Is(err, docker.ErrNotFound) {
			continue // removed since it was listed
		}
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if sa, sb := a.Config.Labels[docker.LabelService], b.Config.Labels[docker.LabelService]; sa != sb {
			return sa < sb
		}
		return a.Name < b.Name
	})
	return result, nil
}

// liveStatus asks docker for the app's current status.
func liveStatus(ctx context.Context, app *repository.Application) (string, []*docker.Container, error) {
	all, err := dockerClient.ComposeContainers(ctx)
	if err != nil {
		return "", nil, err
	}
	containers, err := inspectApp(ctx, app, containerAppOf(app).ProjectName, all)
	if err != nil {
		return "", nil, err
	}
	status, _ := appStatus(containers, time.Now())
	return status, containers, nil
}

// installStatus reports whether a status is about the installation. It stays until the installation
// ends or the user does something with the app, whatever the containers do.
func installStatus(status string) bool {
	return status == StatusInstalling || status == StatusFailed
}

func containerAppOf(app *repository.Application) repository.ContainerApp {
	var containerApp repository.ContainerApp
	repository.GetDB().Where("application_id = ?", app.ID).Limit(1).Find(&containerApp)
	return containerApp
}

// statusMu makes reading the containers and storing the result one step, so that an older result
// never replaces a newer one.
var statusMu sync.Mutex

// RefreshStatus stores the app's current status after an action on it, and updates app.Status.
// Unlike the watcher it also ends the installing and failed statuses.
func RefreshStatus(app *repository.Application) error {
	ctx, cancel := context.WithTimeout(context.Background(), dockerTimeout)
	defer cancel()

	statusMu.Lock()
	defer statusMu.Unlock()
	status, containers, err := liveStatus(ctx, app)
	if err != nil {
		return err
	}
	containerStates.set(app.ID, containers)
	defer statusChanges.notify()
	return storeStatus(app, status)
}

// storeStatus saves an app's status. The caller notifies statusChanges.
func storeStatus(app *repository.Application, status string) error {
	// Only this column: the app may be changed elsewhere at the same time
	if err := repository.GetDB().Model(&repository.Application{}).Where("id = ?", app.ID).UpdateColumn("status", status).Error; err != nil {
		return fmt.Errorf("failed to store the app's status: %w", err)
	}
	app.Status = status
	return nil
}

// WatchStatus keeps the stored status of all container apps equal to what their containers do,
// until the context ends. It waits for docker when that is not installed or not running.
func WatchStatus(ctx context.Context) {
	// Installations run inside a request, so none can have survived a restart of the panel
	if err := repository.GetDB().Model(&repository.Application{}).
		Where("language = ? AND status = ?", "docker", StatusInstalling).
		UpdateColumn("status", StatusFailed).Error; err != nil {
		log.Printf("[status] Failed to end interrupted installations: %v", err)
	}

	w := &statusWatcher{wake: make(chan struct{}, 1), dirty: make(map[uint]bool)}
	go w.run(ctx)

	delay := time.Second
	reported := false
	for ctx.Err() == nil {
		err := dockerClient.StateEvents(ctx, func() {
			log.Print("[status] Connected to docker")
			delay, reported = time.Second, false
			w.setConnected(true) // after the events started, so that no change is missed in between
		}, w.handle)
		if ctx.Err() != nil {
			return
		}
		w.setConnected(false)
		if !reported {
			log.Printf("[status] Waiting for docker: %v", err)
			reported = true
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
		delay = min(delay*2, maxRetryDelay)
	}
}

// statusWatcher collects what changed and checks it in one goroutine.
type statusWatcher struct {
	wake chan struct{}

	mu        sync.Mutex
	connected bool
	all       bool           // check every app
	dirty     map[uint]bool  // apps to check again
	events    []docker.Event // events not yet assigned to an app
}

func (w *statusWatcher) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *statusWatcher) setConnected(connected bool) {
	w.mu.Lock()
	w.connected, w.all = connected, true
	w.mu.Unlock()
	w.signal()
}

func (w *statusWatcher) handle(e docker.Event) {
	w.mu.Lock()
	w.events = append(w.events, e)
	w.mu.Unlock()
	w.signal()
}

func (w *statusWatcher) recheck(id uint, after time.Duration) {
	time.AfterFunc(after, func() {
		w.mu.Lock()
		w.dirty[id] = true
		w.mu.Unlock()
		w.signal()
	})
}

// retryAll checks every app again soon, because a failed check has lost track of what changed.
func (w *statusWatcher) retryAll() {
	time.AfterFunc(5*time.Second, func() {
		w.mu.Lock()
		w.all = true
		w.mu.Unlock()
		w.signal()
	})
}

func (w *statusWatcher) run(ctx context.Context) {
	resync := time.NewTicker(resyncInterval)
	defer resync.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-resync.C:
			w.mu.Lock()
			w.all = true
			w.mu.Unlock()
		case <-w.wake:
			select {
			case <-ctx.Done():
				return
			case <-time.After(eventDelay):
			}
		}
		if err := w.check(ctx); err != nil && ctx.Err() == nil {
			log.Printf("[status] %v", err)
			w.retryAll()
		}
	}
}

// check brings the stored status of all apps with changes up to date.
func (w *statusWatcher) check(ctx context.Context) error {
	w.mu.Lock()
	connected, all, dirty, events := w.connected, w.all, w.dirty, w.events
	w.all, w.dirty, w.events = false, make(map[uint]bool), nil
	w.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()
	statusMu.Lock()
	defer statusMu.Unlock()

	var apps []repository.Application
	if err := repository.GetDB().Where("language = ?", "docker").Find(&apps).Error; err != nil {
		return fmt.Errorf("failed to load apps: %w", err)
	}
	// One notification for all changes of this check. Also without a new status, because the state of
	// single containers may have changed.
	defer statusChanges.notify()
	if !connected {
		containerStates.clear()
		for i := range apps {
			if apps[i].Status != StatusUnknown && !installStatus(apps[i].Status) {
				if err := storeStatus(&apps[i], StatusUnknown); err != nil {
					return err
				}
			}
		}
		return nil
	}

	var containerApps []repository.ContainerApp
	if err := repository.GetDB().Find(&containerApps).Error; err != nil {
		return fmt.Errorf("failed to load apps: %w", err)
	}
	projects := make(map[uint]string, len(containerApps))
	for _, ca := range containerApps {
		projects[ca.ApplicationID] = ca.ProjectName
	}
	containers, err := dockerClient.ComposeContainers(ctx)
	if err != nil {
		return err
	}

	for i := range apps {
		app := &apps[i]
		affected := all || dirty[app.ID]
		for j := 0; !affected && j < len(events); j++ {
			affected = ownsContainer(app, projects[app.ID], events[j].Actor.Attributes)
		}
		if !affected {
			continue
		}
		own, err := inspectApp(ctx, app, projects[app.ID], containers)
		if err != nil {
			return err
		}
		containerStates.set(app.ID, own)
		status, recheck := appStatus(own, time.Now())
		if recheck > 0 {
			w.recheck(app.ID, recheck)
		}
		if status != app.Status && !installStatus(app.Status) {
			if err := storeStatus(app, status); err != nil {
				return err
			}
		}
	}
	return nil
}

// broadcast wakes every subscriber. Each wakes at least once after the last notify, however slow it is.
type broadcast struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

var statusChanges = &broadcast{subs: make(map[chan struct{}]struct{})}

func (b *broadcast) subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

func (b *broadcast) notify() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
