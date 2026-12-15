package containerapps

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/live"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

const (
	// How often the resource usage of an app's containers is read while someone looks at the app.
	usageInterval = 3 * time.Second
	// CPU use is a difference between two readings. Over a shorter time it says little.
	minUsageInterval = time.Second
)

// registerLiveTopics makes the statuses and resource usage of apps available to the live stream.
func registerLiveTopics() {
	live.Register("apps", func(string) (live.Source, error) { return watchApps, nil })
	live.Register("app", func(arg string) (live.Source, error) {
		id, err := strconv.ParseUint(arg, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid application ID %q", arg)
		}
		return func(ctx context.Context, publish func(any)) { watchApp(ctx, uint(id), publish) }, nil
	})
}

// LiveApp is an app in the live stream.
type LiveApp struct {
	ID         uint            `json:"id"`
	Status     string          `json:"status"`
	Containers []LiveContainer `json:"containers"`
}

// LiveContainer is a container with its resource usage. The usage is only known in the topic of a
// single app, and only while the container runs.
type LiveContainer struct {
	ContainerStatus
	CPUPercent *float64 `json:"cpu_percent,omitempty"` // 100 is one core
	Memory     *uint64  `json:"memory,omitempty"`      // bytes
}

func liveApp(id uint, status string) LiveApp {
	app := LiveApp{ID: id, Status: status, Containers: []LiveContainer{}}
	for _, c := range containerStates.get(id) {
		app.Containers = append(app.Containers, LiveContainer{ContainerStatus: c})
	}
	return app
}

// watchApps publishes the status and containers of all apps after every change. It asks docker for
// nothing: WatchStatus keeps these up to date anyway.
func watchApps(ctx context.Context, publish func(any)) {
	changed, unsubscribe := statusChanges.Subscribe()
	defer unsubscribe()
	for {
		var apps []repository.Application
		if err := repository.GetDB().Select("id", "status").Order("id").Find(&apps).Error; err != nil {
			errs.Log("[live]", errs.Wrap(err, "Failed to load the apps"))
		} else {
			result := make([]LiveApp, len(apps))
			for i, app := range apps {
				result[i] = liveApp(app.ID, app.Status)
			}
			publish(result)
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

// watchApp publishes one app with the resource usage of its running containers.
func watchApp(ctx context.Context, id uint, publish func(any)) {
	changed, unsubscribe := statusChanges.Subscribe()
	defer unsubscribe()
	meter := usageMeter{read: dockerClient.Usage, last: make(map[string]measurement)}

	for first := true; ; first = false {
		var app repository.Application
		if err := repository.GetDB().Select("id", "status").Where("id = ?", id).Limit(1).Find(&app).Error; err != nil || app.ID == 0 {
			return // deleted
		}
		result := liveApp(app.ID, app.Status)
		running := meter.measure(ctx, result.Containers)
		publish(result)

		var next <-chan time.Time // without running containers there is nothing to measure
		if running {
			interval := usageInterval
			if first {
				interval = minUsageInterval // the first CPU value needs a second reading
			}
			next = time.After(interval)
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-next:
		}
	}
}

type measurement struct {
	usage      docker.Usage
	cpuPercent *float64
}

// usageMeter turns docker's counters into current usage.
type usageMeter struct {
	read func(ctx context.Context, id string) (docker.Usage, error)
	last map[string]measurement // by container ID
}

// measure fills in the usage of the running containers and reports whether there are any.
func (m *usageMeter) measure(ctx context.Context, containers []LiveContainer) bool {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()

	var wg sync.WaitGroup
	usages := make([]*docker.Usage, len(containers))
	running := false
	for i := range containers {
		if containers[i].State != "running" {
			continue
		}
		running = true
		wg.Go(func() {
			// A container that just stopped has no usage; its new state follows in a moment
			if usage, err := m.read(ctx, containers[i].ID); err == nil && !usage.Read.IsZero() {
				usages[i] = &usage
			}
		})
	}
	wg.Wait()

	current := make(map[string]measurement, len(containers))
	for i, usage := range usages {
		if usage == nil {
			continue
		}
		c := &containers[i]
		c.Memory = &usage.Memory
		previous, known := m.last[c.ID]
		result := measurement{usage: *usage}
		if known {
			if usage.Read.Sub(previous.usage.Read) < minUsageInterval-100*time.Millisecond && usage.CPUTime >= previous.usage.CPUTime {
				result = previous // too soon: keep the last value and measure from the same start
			} else if percent, ok := usage.CPUPercent(previous.usage); ok {
				percent = math.Round(percent*10) / 10
				result.cpuPercent = &percent
			}
		}
		c.CPUPercent = result.cpuPercent
		current[c.ID] = result
	}
	m.last = current
	return running
}

// containerCache holds the containers of each app as the status watcher last saw them.
type containerCache struct {
	mu   sync.RWMutex
	apps map[uint][]ContainerStatus
}

var containerStates = &containerCache{apps: make(map[uint][]ContainerStatus)}

func (c *containerCache) get(appID uint) []ContainerStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.apps[appID]
}

func (c *containerCache) set(appID uint, containers []*docker.Container) {
	states := make([]ContainerStatus, len(containers))
	for i, container := range containers {
		states[i] = containerStatus(container)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.apps[appID] = states
}

func (c *containerCache) remove(appID uint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.apps, appID)
}

// clear forgets all containers, because docker cannot be asked about them.
func (c *containerCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.apps = make(map[uint][]ContainerStatus)
}
