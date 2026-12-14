package containerapps

import (
	"testing"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

var testNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type containerOption func(*docker.Container)

func testContainer(state, policy string, options ...containerOption) *docker.Container {
	c := &docker.Container{}
	c.State.Status = state
	c.State.StartedAt = testNow.Add(-time.Hour)
	c.HostConfig.RestartPolicy.Name = policy
	for _, option := range options {
		option(c)
	}
	return c
}

func exit(code int) containerOption { return func(c *docker.Container) { c.State.ExitCode = code } }
func oom(c *docker.Container)       { c.State.OOMKilled = true }
func health(status string) containerOption {
	return func(c *docker.Container) {
		c.State.Health = &struct {
			Status string `json:"Status"`
		}{status}
	}
}
func restartedAgo(d time.Duration) containerOption {
	return func(c *docker.Container) {
		c.RestartCount = 3
		c.State.StartedAt = testNow.Add(-d)
	}
}

func TestAppStatus(t *testing.T) {
	const keep = "unless-stopped"
	up := testContainer("running", keep)
	cases := map[string]struct {
		containers []*docker.Container
		want       string
		recheck    time.Duration
	}{
		"no containers":                  {nil, StatusStopped, 0},
		"running":                        {[]*docker.Container{up, testContainer("running", keep, health("healthy"))}, StatusRunning, 0},
		"healthcheck pending":            {[]*docker.Container{up, testContainer("running", keep, health("starting"))}, StatusStarting, 0},
		"healthcheck failing":            {[]*docker.Container{up, testContainer("running", keep, health("unhealthy"))}, StatusDegraded, 0},
		"migration done":                 {[]*docker.Container{up, testContainer("exited", "no", exit(0))}, StatusRunning, 0},
		"migration failed":               {[]*docker.Container{up, testContainer("exited", "", exit(1))}, StatusDegraded, 0},
		"one service stopped":            {[]*docker.Container{up, testContainer("exited", keep, exit(0))}, StatusDegraded, 0},
		"all stopped":                    {[]*docker.Container{testContainer("exited", keep, exit(137)), testContainer("exited", "always", exit(1))}, StatusStopped, 0},
		"stopped without restart policy": {[]*docker.Container{testContainer("exited", "no", exit(143))}, StatusStopped, 0},
		"crashed":                        {[]*docker.Container{testContainer("exited", "no", exit(1))}, StatusCrashed, 0},
		"out of memory":                  {[]*docker.Container{testContainer("exited", "no", exit(137), oom)}, StatusCrashed, 0},
		"restart loop, waiting":          {[]*docker.Container{testContainer("restarting", keep, exit(1))}, StatusRestarting, 0},
		"restart loop, up for a moment":  {[]*docker.Container{testContainer("running", keep, restartedAgo(2*time.Second))}, StatusRestarting, 8 * time.Second},
		"recovered from a crash":         {[]*docker.Container{testContainer("running", keep, restartedAgo(time.Minute))}, StatusRunning, 0},
		"one service in a loop":          {[]*docker.Container{up, testContainer("restarting", keep)}, StatusDegraded, 0},
		"paused":                         {[]*docker.Container{testContainer("paused", keep)}, StatusStopped, 0},
	}
	for name, tc := range cases {
		status, recheck := appStatus(tc.containers, testNow)
		if status != tc.want || recheck != tc.recheck {
			t.Errorf("%s: got %s after %v, want %s after %v", name, status, recheck, tc.want, tc.recheck)
		}
	}
}

func TestOwnsContainer(t *testing.T) {
	labels := map[string]string{docker.LabelProject: "shop", docker.LabelWorkingDir: "/opt/a/shop"}
	app := &repository.Application{Path: "/opt/a/shop"}
	if !ownsContainer(app, "", labels) || !ownsContainer(app, "shop", labels) {
		t.Error("the app's own container is not recognized")
	}
	if ownsContainer(app, "shop-abc123", labels) {
		t.Error("a container of another project is taken for the app's")
	}
	if ownsContainer(&repository.Application{Path: "/srv/b/shop"}, "", labels) {
		t.Error("a container from another folder is taken for the app's")
	}
}

func TestBroadcastKeepsLastChange(t *testing.T) {
	b := &broadcast{subs: make(map[chan struct{}]struct{})}
	changed, unsubscribe := b.subscribe()
	b.notify()
	b.notify() // must not block on a subscriber that is busy
	select {
	case <-changed:
	default:
		t.Error("subscriber was not notified")
	}
	unsubscribe()
	if len(b.subs) != 0 {
		t.Error("subscriber was not removed")
	}
}
