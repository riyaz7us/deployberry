package containerapps

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

const (
	defaultLogTail = 200
	maxLogTail     = 5000
	// Each stream runs a docker compose process, so one app gets only a few.
	maxLogStreams = 3
	// Proxies close connections that stay silent
	logKeepAlive = 25 * time.Second
)

// followLogs starts `docker compose <args>` in dir and returns its output (stdout and stderr) and a
// function that waits for it to exit. Cancelling ctx kills the process with its children. Tests
// replace it.
var followLogs = func(ctx context.Context, dir string, args []string) (io.ReadCloser, func() error, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, errs.Wrap(err, "Failed to create a pipe")
	}
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = w, w
	ownProcessGroup(cmd)
	err = cmd.Start()
	w.Close() // the process has its own copy; the reader sees EOF once it exits
	if err != nil {
		r.Close()
		return nil, nil, errs.Wrap(err, "Failed to start docker compose logs")
	}
	return r, cmd.Wait, nil
}

// logStreams counts the open log streams of each app.
var logStreams = struct {
	sync.Mutex
	open map[uint]int
}{open: map[uint]int{}}

// openLogStream takes one of the app's stream slots; release gives it back. ok is false when all are taken.
func openLogStream(appID uint) (release func(), ok bool) {
	logStreams.Lock()
	defer logStreams.Unlock()
	if logStreams.open[appID] >= maxLogStreams {
		return nil, false
	}
	logStreams.open[appID]++
	return func() {
		logStreams.Lock()
		defer logStreams.Unlock()
		if logStreams.open[appID]--; logStreams.open[appID] <= 0 {
			delete(logStreams.open, appID)
		}
	}, true
}

// appServices lists the services of the app's compose file.
func appServices(app *repository.Application) ([]string, error) {
	content, err := os.ReadFile(filepath.Join(app.Path, "docker-compose.yml"))
	if err != nil {
		return nil, errs.Wrap(err, "Failed to read the app's compose file")
	}
	return InspectCompose(string(content)).Services, nil
}

// checkService answers with status and reports false when service is set but not one of the app's.
func checkService(c *gin.Context, app *repository.Application, service string, status int) bool {
	if service == "" {
		return true
	}
	services, err := appServices(app)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return false
	}
	if !slices.Contains(services, service) {
		errs.Fail(c, status, fmt.Sprintf("Unknown service %q", service))
		return false
	}
	return true
}

// streamApplicationLogs follows a container app's logs as server-sent events: {"line": "..."} for each
// line of output, and {"end": true, "reason": "..."} when docker compose logs exits on its own.
func streamApplicationLogs(c *gin.Context) {
	app, ok := LoadApp(c)
	if !ok {
		return
	}
	if !app.InDocker() {
		errs.Fail(c, http.StatusBadRequest, "Only container apps have a log stream")
		return
	}
	tail := defaultLogTail
	if value := c.Query("tail"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > maxLogTail {
			errs.Fail(c, http.StatusBadRequest, fmt.Sprintf("tail must be a number from 0 to %d", maxLogTail))
			return
		}
		tail = n
	}
	service := c.Query("service")
	if !checkService(c, app, service, http.StatusNotFound) {
		return
	}
	release, ok := openLogStream(app.ID)
	if !ok {
		errs.Fail(c, http.StatusTooManyRequests, "Too many log streams for this app")
		return
	}
	defer release()

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel() // kills docker compose logs when the client goes away
	args := []string{"logs", "-f", "--no-color", "--tail", strconv.Itoa(tail)}
	if service != "" {
		args = append(args, service)
	}
	output, wait, err := followLogs(ctx, app.Path, args)
	if err != nil {
		errs.Respond(c, http.StatusInternalServerError, err)
		return
	}
	defer output.Close()

	lines := make(chan string)
	readErr := make(chan error, 1)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(output)
		for {
			line, err := reader.ReadString('\n')
			if line = strings.TrimRight(line, "\r\n"); line != "" || err == nil {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					readErr <- err
				}
				return
			}
		}
	}()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.Flush()

	send := func(event any) bool {
		data, _ := json.Marshal(event)
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}

	keepAlive := time.NewTicker(logKeepAlive)
	defer keepAlive.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = wait()
			return
		case <-keepAlive.C:
			if _, err := fmt.Fprint(c.Writer, ": keep-alive\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case line, open := <-lines:
			if open {
				if !send(gin.H{"line": line}) {
					return
				}
				continue
			}
			reason := "The app's containers stopped"
			err := wait()
			select {
			case e := <-readErr:
				err = e
			default:
			}
			if err != nil {
				reason = "docker compose logs stopped: " + err.Error()
			}
			send(gin.H{"end": true, "reason": reason})
			return
		}
	}
}
