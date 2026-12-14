package backups

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
)

// Labels that a compose file can set on its services.
const (
	labelDatabase = "deployberry.backup.database" // mariadb, mysql, postgres or none
	labelExclude  = "deployberry.backup.exclude"  // folders inside the container, separated by commas
	labelStop     = "deployberry.backup.stop"     // "true": stop this service while its files are copied
)

// contents is what a backup of an app consists of.
type contents struct {
	Volumes   []volume   `json:"volumes"`
	Databases []database `json:"databases"`

	excludes     []string // paths on the server
	stop         []string // services to stop during the copy
	databaseDirs []string // where the files of exported databases are on the server
	warnings     []string
}

// mountPoint is a folder inside a service. It identifies a volume also when the volume itself is a
// new one, as unnamed volumes can be.
type mountPoint struct {
	Service string `json:"service"`
	Path    string `json:"path"`
}

// volume is a docker volume that is copied as files.
type volume struct {
	Name   string       `json:"name"`
	Path   string       `json:"path"` // on the server, also inside the snapshot
	Mounts []mountPoint `json:"mounts"`
	Owner  ownership    `json:"owner"` // of the folder itself, which restic does not restore
}

type ownership struct {
	UID  int         `json:"uid"`
	GID  int         `json:"gid"`
	Mode os.FileMode `json:"mode"`
}

// database is a database that is exported as SQL instead of copying its files.
type database struct {
	Service string       `json:"service"`
	Engine  string       `json:"engine"`
	Data    []mountPoint `json:"data"` // volumes with its files, which start empty when it is restored

	containerID string
}

func (d database) fileName() string { return d.Service + ".sql" }

// unsafeWhileRunning are databases that cannot be exported here and whose files are unlikely to be
// consistent when they are copied while in use.
var unsafeWhileRunning = []string{
	"mongo", "couchdb", "clickhouse-server", "influxdb", "elasticsearch", "opensearch", "mssql", "server-oracle",
}

// planContents decides what to back up, from an app's containers. With stopApp, all services except
// exported databases are stopped during the copy.
func planContents(ctx context.Context, appPath string, containers []*docker.Container, stopApp bool,
	volumeInfo func(context.Context, string) (*docker.Volume, error)) (*contents, error) {
	result := &contents{Volumes: []volume{}, Databases: []database{}}
	volumes := make(map[string]*volume)
	inDatabase := make(map[string]bool) // volumes that an export replaces
	skipped := make(map[string]bool)
	var order []string
	projects := make(map[string]bool)
	for _, c := range containers {
		projects[c.Config.Labels[docker.LabelProject]] = true
	}

	for _, c := range containers {
		service := c.Config.Labels[docker.LabelService]
		running := c.State.Status == "running"
		engine, err := databaseEngine(c)
		if err != nil {
			return nil, err
		}

		var exported *database
		if engine != "" && running {
			// The files of a stopped database are consistent and are copied like any others
			i := slices.IndexFunc(result.Databases, func(d database) bool { return d.Service == service })
			if i < 0 {
				result.Databases = append(result.Databases, database{Service: service, Engine: engine, containerID: c.ID})
				i = len(result.Databases) - 1
			}
			exported = &result.Databases[i]
		}

		stopService := stopApp || strings.EqualFold(c.Config.Labels[labelStop], "true")
		if running && exported == nil {
			if stopService {
				if !slices.Contains(result.stop, service) {
					result.stop = append(result.stop, service)
				}
			} else if slices.Contains(unsafeWhileRunning, imageName(c.Config.Image)) {
				result.warnings = append(result.warnings, fmt.Sprintf(
					"The database of %s was copied while running and may be inconsistent. Stop the app during backups to be safe.", service))
			}
		}

		for _, m := range c.Mounts {
			isData := exported != nil && isDatabaseFolder(exported.Engine, c.Config.Env, m.Destination)
			point := mountPoint{Service: service, Path: m.Destination}
			if isData && m.Source != "" {
				result.databaseDirs = append(result.databaseDirs, m.Source)
			}

			switch m.Type {
			case "bind":
				switch {
				case isInside(appPath, m.Source):
					if isData {
						result.excludes = append(result.excludes, m.Source)
					}
				case m.RW && isRegular(m.Source):
					result.warnings = append(result.warnings, fmt.Sprintf(
						"%s of %s is outside the app's folder and was not backed up", m.Source, service))
				}
			case "volume":
				if skipped[m.Name] {
					continue
				}
				v, known := volumes[m.Name]
				if !known {
					info, err := volumeInfo(ctx, m.Name)
					if err != nil {
						return nil, fmt.Errorf("volume %s: %w", m.Name, err)
					}
					if reason := notOurs(info, projects); reason != "" {
						skipped[m.Name] = true
						result.warnings = append(result.warnings, fmt.Sprintf("Volume %s %s and was not backed up", m.Name, reason))
						continue
					}
					v = &volume{Name: m.Name, Path: info.Mountpoint}
					volumes[m.Name] = v
					order = append(order, m.Name)
				}
				if !slices.Contains(v.Mounts, point) {
					v.Mounts = append(v.Mounts, point)
				}
				if isData {
					inDatabase[m.Name] = true
					if !slices.Contains(exported.Data, point) {
						exported.Data = append(exported.Data, point)
					}
				}
			}
		}

		for _, excluded := range strings.Split(c.Config.Labels[labelExclude], ",") {
			if excluded = strings.TrimSpace(excluded); excluded == "" {
				continue
			}
			if p, ok := serverPath(c.Mounts, excluded); ok {
				result.excludes = append(result.excludes, p)
			} else {
				result.warnings = append(result.warnings, fmt.Sprintf("%s: %s is not in a volume, so excluding it has no effect", service, excluded))
			}
		}
	}

	for _, name := range order {
		if !inDatabase[name] {
			result.Volumes = append(result.Volumes, *volumes[name])
		}
	}
	return result, nil
}

// notOurs explains why a volume is left alone, or returns "".
func notOurs(v *docker.Volume, projects map[string]bool) string {
	_, anonymous := v.Labels[docker.LabelAnonymous]
	switch {
	case v.Driver != "local" || len(v.Options) > 0:
		return "is stored outside of docker"
	case !anonymous && !projects[v.Labels[docker.LabelProject]]:
		return "does not belong to this app alone"
	}
	return ""
}

// imageName returns the last part of an image reference, without tag: "mariadb" for "docker.io/library/mariadb:11".
func imageName(image string) string {
	image, _, _ = strings.Cut(image, "@")
	name := path.Base(image)
	name, _, _ = strings.Cut(name, ":")
	return name
}

// databaseEngine returns which kind of database a container runs, or "" for anything else.
func databaseEngine(c *docker.Container) (string, error) {
	switch label := strings.ToLower(c.Config.Labels[labelDatabase]); label {
	case "":
	case "none":
		return "", nil
	case "mariadb", "mysql":
		return engineMySQL, nil
	case "postgres", "postgresql":
		return enginePostgres, nil
	default:
		return "", fmt.Errorf("label %s: unknown database %q", labelDatabase, label)
	}
	// Exact names: there are also images such as postgres-exporter and phpmyadmin
	switch imageName(c.Config.Image) {
	case "mariadb", "mysql", "mysql-server", "percona", "percona-server":
		return engineMySQL, nil
	case "postgres", "postgis", "pgvector", "pgvecto-rs":
		return enginePostgres, nil
	}
	return "", nil
}

// isDatabaseFolder reports whether a mounted folder holds the files of the database.
func isDatabaseFolder(engine string, env []string, folder string) bool {
	data := []string{"/var/lib/mysql"}
	if engine == enginePostgres {
		data = []string{"/var/lib/postgresql"} // /var/lib/postgresql/data before version 18
		for _, e := range env {
			if dir, ok := strings.CutPrefix(e, "PGDATA="); ok {
				data = append(data, dir)
			}
		}
	}
	for _, d := range data {
		if folder == d || strings.HasPrefix(folder, d+"/") {
			return true
		}
	}
	// PGDATA can also be a folder inside the mounted one
	return engine == enginePostgres && slices.ContainsFunc(data[1:], func(d string) bool { return strings.HasPrefix(d, folder+"/") })
}

// serverPath translates a path inside a container to one on the server.
func serverPath(mounts []docker.Mount, inside string) (string, bool) {
	inside = path.Clean(inside)
	var best docker.Mount
	for _, m := range mounts {
		if m.Source != "" && (inside == m.Destination || strings.HasPrefix(inside, m.Destination+"/")) && len(m.Destination) > len(best.Destination) {
			best = m
		}
	}
	if best.Destination == "" {
		return "", false
	}
	return best.Source + strings.TrimPrefix(inside, best.Destination), true
}

func isInside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// isRegular reports whether a path is a file or folder, unlike sockets such as docker's.
func isRegular(p string) bool {
	info, err := os.Stat(p)
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

var errNoContainers = errors.New("the app has no containers. Start it once, so that its data can be found")
