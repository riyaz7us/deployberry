package containerapps

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/globals"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
)

// fakeLogProcess stands in for a docker compose logs process.
type fakeLogProcess struct {
	args   []string
	out    *io.PipeWriter
	exit   chan struct{} // closed by the test: the process ends on its own
	killed chan struct{} // closed when the stream's context is cancelled
}

// logsServer serves the log routes for one container app with the services web and db. Each started
// log process is sent on the returned channel.
func logsServer(t *testing.T) (*httptest.Server, uint, <-chan *fakeLogProcess) {
	t.Helper()
	dataDir, dbPath := globals.DATA_DIR, globals.DB_PATH
	globals.DATA_DIR = t.TempDir()
	globals.DB_PATH = filepath.Join(globals.DATA_DIR, "panel.db")
	t.Cleanup(func() {
		_ = repository.Close()
		globals.DATA_DIR, globals.DB_PATH = dataDir, dbPath
	})
	if err := repository.InitDatabase(); err != nil {
		t.Fatal(err)
	}
	appPath := t.TempDir()
	compose := "services:\n  web:\n    image: nginx\n  db:\n    image: postgres\n"
	if err := os.WriteFile(filepath.Join(appPath, "docker-compose.yml"), []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}
	app := &repository.Application{Path: appPath, Provider: "custom", Title: "blog", Language: "docker", Status: StatusRunning}
	if err := repository.GetDB().Create(app).Error; err != nil {
		t.Fatal(err)
	}

	started := make(chan *fakeLogProcess, 10)
	original := followLogs
	followLogs = func(ctx context.Context, dir string, args []string) (io.ReadCloser, func() error, error) {
		r, w := io.Pipe()
		p := &fakeLogProcess{args: args, out: w, exit: make(chan struct{}), killed: make(chan struct{})}
		go func() {
			select {
			case <-ctx.Done():
				close(p.killed)
				w.Close()
			case <-p.exit:
			}
		}()
		started <- p
		wait := func() error {
			select {
			case <-p.killed:
				return errors.New("killed")
			case <-p.exit:
				return nil
			}
		}
		return r, wait, nil
	}
	t.Cleanup(func() { followLogs = original })

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/applications/:id/logs", getApplicationLogs)
	r.GET("/api/applications/:id/logs/stream", streamApplicationLogs)
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return server, app.ID, started
}

// openStream starts a log stream and returns its response, a reader of its data lines and a function
// that disconnects.
func openStream(t *testing.T, server *httptest.Server, path string) (*http.Response, *bufio.Reader, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); resp.Body.Close() })
	return resp, bufio.NewReader(resp.Body), cancel
}

// nextEvent returns the next data line of a stream, without "data: ".
func nextEvent(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			return strings.TrimSuffix(strings.TrimPrefix(line, "data: "), "\n")
		}
	}
}

func receive(t *testing.T, started <-chan *fakeLogProcess) *fakeLogProcess {
	t.Helper()
	select {
	case p := <-started:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("no log process was started")
		return nil
	}
}

func TestLogStreamLinesAndEnd(t *testing.T) {
	server, id, started := logsServer(t)
	resp, reader, _ := openStream(t, server, fmt.Sprintf("/api/applications/%d/logs/stream?tail=10&service=web", id))
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
	p := receive(t, started)
	if want := []string{"logs", "-f", "--no-color", "--tail", "10", "web"}; !reflect.DeepEqual(p.args, want) {
		t.Errorf("args %v, want %v", p.args, want)
	}

	go func() {
		fmt.Fprint(p.out, "web-1  | first\r\nweb-1  | \"second\"\n\nlast without newline")
		p.out.Close()
		close(p.exit)
	}()
	for _, want := range []string{
		`{"line":"web-1  | first"}`,
		`{"line":"web-1  | \"second\""}`,
		`{"line":""}`,
		`{"line":"last without newline"}`,
		`{"end":true,"reason":"The app's containers stopped"}`,
	} {
		if got := nextEvent(t, reader); got != want {
			t.Errorf("event %s, want %s", got, want)
		}
	}
	if rest, err := io.ReadAll(reader); err != nil || strings.TrimSpace(string(rest)) != "" {
		t.Errorf("after the end event: %q, %v; want the stream closed", rest, err)
	}
}

func TestLogStreamKilledOnDisconnect(t *testing.T) {
	server, id, started := logsServer(t)
	_, reader, disconnect := openStream(t, server, fmt.Sprintf("/api/applications/%d/logs/stream", id))
	p := receive(t, started)
	if want := []string{"logs", "-f", "--no-color", "--tail", "200"}; !reflect.DeepEqual(p.args, want) {
		t.Errorf("args %v, want %v", p.args, want)
	}
	fmt.Fprintln(p.out, "hello")
	nextEvent(t, reader)

	disconnect()
	select {
	case <-p.killed:
	case <-time.After(5 * time.Second):
		t.Fatal("the log process was not killed after the client disconnected")
	}
}

func TestLogStreamLimit(t *testing.T) {
	server, id, started := logsServer(t)
	path := fmt.Sprintf("/api/applications/%d/logs/stream", id)
	var disconnects []context.CancelFunc
	for range maxLogStreams {
		_, _, disconnect := openStream(t, server, path)
		receive(t, started)
		disconnects = append(disconnects, disconnect)
	}
	resp, _, _ := openStream(t, server, path)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(body), "Too many log streams for this app") {
		t.Fatalf("4th stream: status %d, body %s", resp.StatusCode, body)
	}

	// A closed stream frees its slot
	disconnects[0]()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, _, disconnect := openStream(t, server, path)
		if resp.StatusCode == http.StatusOK {
			disconnect()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the slot of a closed stream was not freed")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLogRequestErrors(t *testing.T) {
	server, id, _ := logsServer(t)
	for _, tt := range []struct {
		path string
		want int
	}{
		{fmt.Sprintf("/api/applications/%d/logs/stream?tail=abc", id), http.StatusBadRequest},
		{fmt.Sprintf("/api/applications/%d/logs/stream?tail=5001", id), http.StatusBadRequest},
		{fmt.Sprintf("/api/applications/%d/logs/stream?tail=-1", id), http.StatusBadRequest},
		{fmt.Sprintf("/api/applications/%d/logs/stream?service=cache", id), http.StatusNotFound},
		{"/api/applications/999/logs/stream", http.StatusNotFound},
		{fmt.Sprintf("/api/applications/%d/logs?service=cache", id), http.StatusBadRequest},
	} {
		resp, err := http.Get(server.URL + tt.path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tt.want || !strings.Contains(string(body), `"success":false`) {
			t.Errorf("%s: status %d, body %s, want %d", tt.path, resp.StatusCode, body, tt.want)
		}
	}
}
