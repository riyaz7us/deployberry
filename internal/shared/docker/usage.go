package docker

import (
	"context"
	"net/url"
	"time"
)

// Usage is a reading of a container's resource counters.
type Usage struct {
	Read    time.Time
	CPUTime time.Duration // used since the container started, on all cores together
	Memory  uint64        // bytes, without the file cache that the kernel can drop
}

// CPUPercent returns the CPU use between two readings, where 100 is one core, as "docker stats" shows
// it. It returns false when the readings are not from the same run of the container.
func (u Usage) CPUPercent(previous Usage) (float64, bool) {
	elapsed := u.Read.Sub(previous.Read)
	if elapsed <= 0 || u.CPUTime < previous.CPUTime {
		return 0, false
	}
	return float64(u.CPUTime-previous.CPUTime) / float64(elapsed) * 100, true
}

// Usage reads a running container's counters once. It does not make docker collect them continuously.
func (c *Client) Usage(ctx context.Context, id string) (Usage, error) {
	var stats struct {
		Read     time.Time `json:"read"`
		CPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"` // nanoseconds
			} `json:"cpu_usage"`
		} `json:"cpu_stats"`
		MemoryStats struct {
			Usage uint64            `json:"usage"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
	}
	query := url.Values{"stream": {"false"}, "one-shot": {"true"}}
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/stats", query, &stats); err != nil {
		return Usage{}, failed(err, "Failed to read the resource usage of container %s", id)
	}

	memory := stats.MemoryStats.Usage
	cache, ok := stats.MemoryStats.Stats["inactive_file"] // cgroup v2
	if v1, isV1 := stats.MemoryStats.Stats["total_inactive_file"]; isV1 {
		cache, ok = v1, true
	}
	if ok && cache < memory {
		memory -= cache
	}
	return Usage{Read: stats.Read, CPUTime: time.Duration(stats.CPUStats.CPUUsage.TotalUsage), Memory: memory}, nil
}
