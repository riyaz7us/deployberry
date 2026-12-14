//go:build linux

package sysinfo

import (
	"context"
	"time"
)

const watchInterval = 10 * time.Second

// Watch publishes the server's resource usage until the context ends.
func Watch(ctx context.Context, publish func(any)) {
	GetResourceUsage() // CPU use is measured since the previous call, which may be long ago
	wait := 500 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		publish(GetResourceUsage())
		wait = watchInterval
	}
}
