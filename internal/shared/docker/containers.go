package docker

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
)

// Labels that docker compose sets on every container it creates.
const (
	LabelProject    = "com.docker.compose.project"
	LabelWorkingDir = "com.docker.compose.project.working_dir"
	LabelService    = "com.docker.compose.service"
	LabelOneOff     = "com.docker.compose.oneoff" // "True" for containers of "docker compose run"
)

// ContainerSummary is an entry of the container list.
type ContainerSummary struct {
	ID     string            `json:"Id"`
	Labels map[string]string `json:"Labels"`
}

// Container holds the details of one container that the panel uses.
type Container struct {
	ID           string  `json:"Id"`
	Name         string  `json:"Name"` // starts with a slash
	RestartCount int     `json:"RestartCount"`
	State        State   `json:"State"`
	Mounts       []Mount `json:"Mounts"`
	Config       struct {
		Image  string            `json:"Image"`
		Env    []string          `json:"Env"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	HostConfig struct {
		Memory        int64 `json:"Memory"` // limit in bytes, 0 without one
		RestartPolicy struct {
			Name string `json:"Name"` // "", "no", "always", "unless-stopped" or "on-failure"
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
}

// State is the runtime state of a container.
type State struct {
	Status    string    `json:"Status"` // created, running, paused, restarting, removing, exited or dead
	OOMKilled bool      `json:"OOMKilled"`
	ExitCode  int       `json:"ExitCode"`
	StartedAt time.Time `json:"StartedAt"`
	Health    *struct {
		Status string `json:"Status"` // none, starting, healthy or unhealthy
	} `json:"Health"` // nil without a healthcheck
}

// HealthStatus returns starting, healthy or unhealthy, or "" for a container without a healthcheck.
func (s State) HealthStatus() string {
	if s.Health == nil || s.Health.Status == "none" {
		return ""
	}
	return s.Health.Status
}

// ComposeContainers lists all compose containers, also stopped ones, except those of "compose run".
func (c *Client) ComposeContainers(ctx context.Context) ([]ContainerSummary, error) {
	query := filters(map[string][]string{"label": {LabelProject}})
	query.Set("all", "1")
	var all []ContainerSummary
	if err := c.getJSON(ctx, "/containers/json", query, &all); err != nil {
		return nil, failed(err, "Failed to list the containers")
	}
	result := make([]ContainerSummary, 0, len(all))
	for _, container := range all {
		if !strings.EqualFold(container.Labels[LabelOneOff], "true") {
			result = append(result, container)
		}
	}
	return result, nil
}

// Inspect returns the details of a container, or ErrNotFound.
func (c *Client) Inspect(ctx context.Context, id string) (*Container, error) {
	var container Container
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/json", nil, &container); err != nil {
		return nil, failed(err, "Failed to inspect container %s", id)
	}
	return &container, nil
}

// Event is something that happened to a container.
type Event struct {
	Action string `json:"Action"` // such as start, die or "health_status: healthy"
	Actor  struct {
		ID         string            `json:"ID"`
		Attributes map[string]string `json:"Attributes"` // the container's labels, name, image and exitCode
	} `json:"Actor"`
}

// stateEvents are the events that can change what state a container is in. Others, such as the
// exec events of every healthcheck, are far more frequent.
var stateEvents = []string{
	"create", "start", "die", "stop", "oom", "pause", "unpause", "rename", "destroy", "health_status",
}

// StateEvents reports state changes of compose containers until the context ends or the connection
// breaks, which is always returned as an error. It calls connected once events are being received.
func (c *Client) StateEvents(ctx context.Context, connected func(), handle func(Event)) error {
	resp, err := c.get(ctx, "/events", filters(map[string][]string{
		"type": {"container"}, "label": {LabelProject}, "event": stateEvents,
	}))
	if err != nil {
		return failed(err, "Failed to follow the Docker events")
	}
	defer resp.Body.Close()
	connected()

	decoder := json.NewDecoder(resp.Body)
	for {
		var event Event
		if err := decoder.Decode(&event); err != nil {
			return errs.Wrap(err, "The Docker event stream ended")
		}
		handle(event)
	}
}

// Mount is storage that is attached to a container.
type Mount struct {
	Type        string `json:"Type"` // volume, bind or tmpfs
	Name        string `json:"Name"` // of a volume
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
	RW          bool   `json:"RW"`
}

// Volume holds the details of a volume.
type Volume struct {
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver"`
	Mountpoint string            `json:"Mountpoint"`
	Labels     map[string]string `json:"Labels"`
	Options    map[string]string `json:"Options"` // set for storage elsewhere, such as NFS
}

// LabelAnonymous marks volumes that docker created without a name.
const LabelAnonymous = "com.docker.volume.anonymous"

// Volume returns the details of a volume, or ErrNotFound.
func (c *Client) Volume(ctx context.Context, name string) (*Volume, error) {
	var volume Volume
	if err := c.getJSON(ctx, "/volumes/"+url.PathEscape(name), nil, &volume); err != nil {
		return nil, failed(err, "Failed to inspect volume %s", name)
	}
	return &volume, nil
}
