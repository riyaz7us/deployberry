// Package docker is a small read-only client for the Docker Engine API. It covers what the panel
// shows about containers; everything that changes them goes through the docker compose CLI.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const defaultSocket = "/var/run/docker.sock"

// ErrNotFound is returned for a container that does not exist (any more).
var ErrNotFound = errors.New("container not found")

// Client talks to the Docker Engine over its unix socket. It is safe for concurrent use.
type Client struct {
	http *http.Client

	mu      sync.Mutex
	version string // API version of the daemon, "" until the first request
}

// New returns a client for the daemon of this server. DOCKER_HOST is respected when it names a unix socket.
func New() *Client {
	socket := defaultSocket
	if path, ok := strings.CutPrefix(os.Getenv("DOCKER_HOST"), "unix://"); ok && path != "" {
		socket = path
	}
	return NewForSocket(socket)
}

// NewForSocket returns a client for the daemon that listens on the given unix socket.
func NewForSocket(socket string) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &Client{http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
		IdleConnTimeout: 30 * time.Second,
	}}}
}

// apiVersion returns the daemon's API version. Distributions ship very different Docker releases and
// new ones drop old API versions, so no fixed version works everywhere.
func (c *Client) apiVersion(ctx context.Context) (string, error) {
	c.mu.Lock()
	version := c.version
	c.mu.Unlock()
	if version != "" {
		return version, nil
	}

	resp, err := c.do(ctx, "/_ping", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	version = resp.Header.Get("Api-Version")
	if version == "" {
		return "", errors.New("docker did not report its API version")
	}
	c.mu.Lock()
	c.version = version
	c.mu.Unlock()
	return version, nil
}

// do sends a GET request. The caller closes the body of a successful response.
func (c *Client) do(ctx context.Context, path string, query url.Values) (*http.Response, error) {
	u := url.URL{Scheme: "http", Host: "docker", Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// The daemon may come back as another release
		c.mu.Lock()
		c.version = ""
		c.mu.Unlock()
		return nil, fmt.Errorf("docker is not reachable: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}

	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	return nil, fmt.Errorf("docker API %s: %s %s", path, resp.Status, body.Message)
}

// get sends a request to a versioned endpoint.
func (c *Client) get(ctx context.Context, path string, query url.Values) (*http.Response, error) {
	version, err := c.apiVersion(ctx)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, "/v"+version+path, query)
}

func (c *Client) getJSON(ctx context.Context, path string, query url.Values, result any) error {
	resp, err := c.get(ctx, path, query)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("docker API %s: %w", path, err)
	}
	return nil
}

func filters(f map[string][]string) url.Values {
	data, _ := json.Marshal(f)
	return url.Values{"filters": {string(data)}}
}
