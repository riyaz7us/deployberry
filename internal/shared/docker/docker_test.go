package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDaemon serves a Docker API on a unix socket and returns a client for it.
func fakeDaemon(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("", "dk") // t.TempDir can exceed the length limit of socket paths
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "d.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close(); _ = os.RemoveAll(dir) })
	return NewForSocket(socket)
}

func ping(mux *http.ServeMux, version string) {
	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Api-Version", version) })
}

func TestComposeContainers(t *testing.T) {
	mux := http.NewServeMux()
	ping(mux, "1.43") // the daemon's version is used, also when it is old
	mux.HandleFunc("/v1.43/containers/json", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "1" || !strings.Contains(r.URL.Query().Get("filters"), LabelProject) {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		fmt.Fprintf(w, `[{"Id":"a","Labels":{%q:"False"}},{"Id":"b","Labels":{%q:"True"}}]`, LabelOneOff, LabelOneOff)
	})
	got, err := fakeDaemon(t, mux).ComposeContainers(context.Background())
	if err != nil || len(got) != 1 || got[0].ID != "a" {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestInspectErrors(t *testing.T) {
	mux := http.NewServeMux()
	ping(mux, "1.50")
	mux.HandleFunc("/v1.50/containers/broken/json", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"message":"disk on fire"}`)
	})
	client := fakeDaemon(t, mux)
	if _, err := client.Inspect(context.Background(), "gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing container: %v", err)
	}
	if _, err := client.Inspect(context.Background(), "broken"); err == nil || !strings.Contains(err.Error(), "disk on fire") {
		t.Errorf("docker's message is lost: %v", err)
	}
}

func TestStateEvents(t *testing.T) {
	mux := http.NewServeMux()
	ping(mux, "1.50")
	mux.HandleFunc("/v1.50/events", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"Action":"die","Actor":{"ID":"a","Attributes":{"exitCode":"1"}}}`+"\n")
		fmt.Fprint(w, `{"Action":"health_status: healthy","Actor":{"ID":"b"}}`+"\n")
	})
	var actions []string
	connected := false
	err := fakeDaemon(t, mux).StateEvents(context.Background(),
		func() { connected = true }, func(e Event) { actions = append(actions, e.Action) })
	if err == nil {
		t.Error("the end of the stream is not reported")
	}
	if !connected || strings.Join(actions, ",") != "die,health_status: healthy" {
		t.Errorf("connected %v, got %v", connected, actions)
	}
}

func TestUnreachable(t *testing.T) {
	client := NewForSocket(filepath.Join(t.TempDir(), "missing.sock"))
	if _, err := client.ComposeContainers(context.Background()); err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Errorf("got %v", err)
	}
}

func TestUsageMemory(t *testing.T) {
	stats := map[string]string{
		"v2": `{"usage":1000,"stats":{"inactive_file":300}}`,
		"v1": `{"usage":1000,"stats":{"inactive_file":1,"total_inactive_file":400}}`,
		"no": `{"usage":1000,"stats":{}}`,
	}
	mux := http.NewServeMux()
	ping(mux, "1.50")
	mux.HandleFunc("/v1.50/containers/{id}/stats", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("stream") != "false" || r.URL.Query().Get("one-shot") != "true" {
			t.Errorf("docker would collect stats continuously: %s", r.URL.RawQuery)
		}
		fmt.Fprintf(w, `{"read":"2026-01-01T00:00:00Z","cpu_stats":{"cpu_usage":{"total_usage":5}},"memory_stats":%s}`, stats[r.PathValue("id")])
	})
	client := fakeDaemon(t, mux)
	for id, want := range map[string]uint64{"v2": 700, "v1": 600, "no": 1000} {
		usage, err := client.Usage(context.Background(), id)
		if err != nil || usage.Memory != want || usage.CPUTime != 5 {
			t.Errorf("%s: got %+v, %v", id, usage, err)
		}
	}
}
