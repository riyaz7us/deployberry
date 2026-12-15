package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/live"

	"github.com/gin-gonic/gin"
)

const (
	maxTopics = 20
	// Proxies close connections that stay silent
	keepAliveInterval = 25 * time.Second
)

// streamHandler sends live data as server-sent events: the latest value of each topic in ?topics=a,b at
// first, and again whenever one changes.
func streamHandler(c *gin.Context) {
	topics := strings.Split(c.Query("topics"), ",")
	if len(topics) > maxTopics {
		errs.Fail(c, http.StatusBadRequest, "Too many topics")
		return
	}
	subscription, err := live.Subscribe(topics)
	if err != nil {
		errs.Respond(c, http.StatusBadRequest, err)
		return
	}
	defer subscription.Close()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.Flush()

	keepAlive := time.NewTicker(keepAliveInterval)
	defer keepAlive.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-keepAlive.C:
			if _, err := fmt.Fprint(c.Writer, ": keep-alive\n\n"); err != nil {
				return
			}
		case <-subscription.Changed():
			for _, message := range subscription.Next() {
				data, err := json.Marshal(message)
				if err != nil {
					return
				}
				if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
					return
				}
			}
		}
		c.Writer.Flush()
	}
}
