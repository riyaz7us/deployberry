//go:build linux

package handlers

import (
	"encoding/json"
	"io"
	"time"

	"github.com/riyaz7us/deployberry/internal/core/sysinfo"

	"github.com/gin-gonic/gin"
)

func CheckResourceUsage(c *gin.Context) {
	// Set mandatory headers for SSE
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("Access-Control-Allow-Origin", "*")

	isFirst := true
	c.Stream(func(w io.Writer) bool {
		if !isFirst {
			time.Sleep(10 * time.Second)
		} else {
			isFirst = false
		}

		stats := sysinfo.GetResourceUsage()

		if _, err := w.Write([]byte("data: ")); err != nil {
			return false
		}
		if err := json.NewEncoder(w).Encode(stats); err != nil {
			return false
		}
		if _, err := w.Write([]byte("\n")); err != nil {
			return false
		}
		return true // Continue streaming
	})
}
