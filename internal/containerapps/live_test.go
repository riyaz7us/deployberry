package containerapps

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
)

func TestUsageMeter(t *testing.T) {
	var usage docker.Usage
	var readErr error
	m := usageMeter{
		read: func(context.Context, string) (docker.Usage, error) { return usage, readErr },
		last: make(map[string]measurement),
	}
	measure := func(at, cpu time.Duration) LiveContainer {
		usage = docker.Usage{Read: testNow.Add(at), CPUTime: cpu, Memory: 100}
		containers := []LiveContainer{{ContainerStatus: ContainerStatus{ID: "a", State: "running"}}}
		if !m.measure(context.Background(), containers) {
			t.Error("the running container is not recognized")
		}
		return containers[0]
	}
	percent := func(c LiveContainer) float64 {
		if c.CPUPercent == nil {
			return -1
		}
		return *c.CPUPercent
	}

	if c := measure(0, time.Second); percent(c) != -1 || c.Memory == nil || *c.Memory != 100 {
		t.Errorf("first reading: %v", c)
	}
	if got := percent(measure(2*time.Second, 2*time.Second)); got != 50 {
		t.Errorf("one second of CPU in two: %v", got)
	}
	// A status change leads to an extra reading, which must not become a spike
	if got := percent(measure(2100*time.Millisecond, 2100*time.Millisecond)); got != 50 {
		t.Errorf("reading right after another: %v", got)
	}
	if got := percent(measure(4*time.Second, 6*time.Second)); got != 200 {
		t.Errorf("two busy cores: %v", got)
	}
	if got := percent(measure(7*time.Second, time.Second)); got != -1 {
		t.Errorf("restarted container: %v", got)
	}

	readErr = errors.New("gone")
	if c := measure(9*time.Second, 2*time.Second); c.Memory != nil || c.CPUPercent != nil {
		t.Errorf("failed reading: %v", c)
	}
	stopped := []LiveContainer{{ContainerStatus: ContainerStatus{ID: "a", State: "exited"}}}
	if m.measure(context.Background(), stopped) {
		t.Error("a stopped container is measured")
	}
}
