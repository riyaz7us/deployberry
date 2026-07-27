package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"deployberry/core/utils/sysinfo"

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

		jsonData, err := json.Marshal(stats)
		if err != nil {
			return false // Stop streaming if marshalling fails
		}

		// SSE requires the format: "data: <your-message>\n\n"
		message := fmt.Sprintf("data: %v\n\n", string(jsonData))

		fmt.Println("[SSE] Sending stats event...")
		if _, err := w.Write([]byte(message)); err != nil {
			fmt.Printf("[SSE] Connection closed/broken: %v\n", err)
			return false // Stop streaming if connection is broken
		}
		return true // Continue streaming
	})
}
