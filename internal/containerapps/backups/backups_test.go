package backups

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/globals"

	"github.com/gin-gonic/gin"
)

func container(service, image, state string, labels map[string]string, mounts ...docker.Mount) *docker.Container {
	c := &docker.Container{ID: service + "-id", Mounts: mounts}
	c.State.Status = state
	c.Config.Image = image
	c.Config.Labels = map[string]string{docker.LabelService: service, docker.LabelProject: "shop"}
	for k, v := range labels {
		c.Config.Labels[k] = v
	}
	return c
}

func vol(name, destination string) docker.Mount {
	return docker.Mount{Type: "volume", Name: name, Source: "/volumes/" + name, Destination: destination, RW: true}
}

// ownVolumes answers for volumes of the app, except for names that say otherwise.
func ownVolumes(_ context.Context, name string) (*docker.Volume, error) {
	v := &docker.Volume{Name: name, Driver: "local", Mountpoint: "/volumes/" + name, Labels: map[string]string{docker.LabelProject: "shop"}}
	switch {
	case strings.HasPrefix(name, "anonymous"):
		v.Labels = map[string]string{docker.LabelAnonymous: ""}
	case strings.HasPrefix(name, "nfs"):
		v.Options = map[string]string{"type": "nfs"}
	case strings.HasPrefix(name, "foreign"):
		v.Labels = nil
	}
	return v, nil
}

func plan(t *testing.T, stop bool, containers ...*docker.Container) *contents {
	t.Helper()
	c, err := planContents(context.Background(), "/apps/shop", containers, stop, ownVolumes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func volumeNames(c *contents) []string {
	names := []string{}
	for _, v := range c.Volumes {
		names = append(names, v.Name)
	}
	return names
}

func TestPlanExportsDatabasesAndCopiesTheRest(t *testing.T) {
	c := plan(t, false,
		container("app", "wordpress:6-apache", "running", map[string]string{labelExclude: "/var/www/html/cache, /nowhere"}, vol("files", "/var/www/html")),
		container("cron", "wordpress:6-apache", "running", nil, vol("files", "/site"), vol("anonymous1", "/tmp/x")),
		container("db", "docker.io/library/mariadb:11.4", "running", nil, vol("data", "/var/lib/mysql"), vol("dumps", "/dumps")),
	)
	if got := volumeNames(c); !reflect.DeepEqual(got, []string{"files", "anonymous1", "dumps"}) {
		t.Errorf("volumes: %v", got)
	}
	if want := []mountPoint{{"app", "/var/www/html"}, {"cron", "/site"}}; !reflect.DeepEqual(c.Volumes[0].Mounts, want) {
		t.Errorf("shared volume: %v", c.Volumes[0].Mounts)
	}
	if len(c.Databases) != 1 || c.Databases[0].Engine != engineMySQL || !reflect.DeepEqual(c.Databases[0].Data, []mountPoint{{"db", "/var/lib/mysql"}}) {
		t.Errorf("databases: %+v", c.Databases)
	}
	if !reflect.DeepEqual(c.excludes, []string{"/volumes/files/cache"}) || len(c.warnings) != 1 || len(c.stop) != 0 {
		t.Errorf("excludes %v, warnings %v, stop %v", c.excludes, c.warnings, c.stop)
	}
}

func TestPlanCopiesFilesOfStoppedDatabase(t *testing.T) {
	c := plan(t, true, container("db", "postgres:17", "exited", nil, vol("data", "/var/lib/postgresql/data")))
	if len(c.Databases) != 0 || !reflect.DeepEqual(volumeNames(c), []string{"data"}) || len(c.stop) != 0 {
		t.Errorf("databases %v, volumes %v, stop %v", c.Databases, volumeNames(c), c.stop)
	}
}

func TestPlanStopsEverythingButExportedDatabases(t *testing.T) {
	containers := []*docker.Container{
		container("app", "app", "running", nil),
		container("db", "mysql:8", "running", nil),
		container("mongo", "mongo:8", "running", nil),
		container("queue", "redis:7", "running", map[string]string{labelStop: "true"}),
		container("task", "app", "exited", nil),
	}
	if c := plan(t, true, containers...); !reflect.DeepEqual(c.stop, []string{"app", "mongo", "queue"}) || len(c.warnings) != 0 {
		t.Errorf("stop %v, warnings %v", c.stop, c.warnings)
	}
	if c := plan(t, false, containers...); !reflect.DeepEqual(c.stop, []string{"queue"}) || len(c.warnings) != 1 {
		t.Errorf("stop %v, warnings %v", c.stop, c.warnings)
	}
}

func TestPlanLeavesForeignDataAlone(t *testing.T) {
	outside := t.TempDir()
	bind := func(source string, rw bool) docker.Mount {
		return docker.Mount{Type: "bind", Source: source, Destination: "/x", RW: rw}
	}
	c := plan(t, false, container("app", "app", "running", nil,
		vol("nfs", "/a"), vol("foreign", "/b"), bind(outside, true), bind(outside, false),
		bind("/apps/shop/html", true), bind("/does/not/exist.sock", true)))
	if len(c.Volumes) != 0 || len(c.warnings) != 3 {
		t.Errorf("volumes %v, warnings %v", volumeNames(c), c.warnings)
	}
}

// A database in the app's folder must not be copied while it runs.
func TestPlanExcludesDatabaseInAppFolder(t *testing.T) {
	mount := docker.Mount{Type: "bind", Source: "/apps/shop/db", Destination: "/var/lib/mysql", RW: true}
	c := plan(t, false, container("db", "mariadb", "running", nil, mount))
	if !reflect.DeepEqual(c.excludes, []string{"/apps/shop/db"}) || !reflect.DeepEqual(c.databaseDirs, []string{"/apps/shop/db"}) {
		t.Errorf("excludes %v, folders %v", c.excludes, c.databaseDirs)
	}
}

func TestDatabaseEngine(t *testing.T) {
	cases := []struct{ image, label, want string }{
		{"mariadb:11", "", engineMySQL}, {"ghcr.io/x/mysql@sha256:abc", "", engineMySQL}, {"localhost:5000/postgres:17", "", enginePostgres},
		{"postgis/postgis:17", "", enginePostgres}, {"phpmyadmin", "", ""}, {"prometheuscommunity/postgres-exporter", "", ""},
		{"my-own-db", "postgres", enginePostgres}, {"mysql:8", "none", ""},
	}
	for _, tc := range cases {
		c := container("db", tc.image, "running", nil)
		if tc.label != "" {
			c.Config.Labels[labelDatabase] = tc.label
		}
		if got, err := databaseEngine(c); err != nil || got != tc.want {
			t.Errorf("%s with label %q: got %q, %v", tc.image, tc.label, got, err)
		}
	}
	if _, err := databaseEngine(container("db", "x", "running", map[string]string{labelDatabase: "postgre"})); err == nil {
		t.Error("a misspelled label was ignored, so the database would not be exported")
	}
}

func TestIsDatabaseFolder(t *testing.T) {
	custom := []string{"PGDATA=/data/pg"}
	cases := []struct {
		engine, folder string
		env            []string
		want           bool
	}{
		{engineMySQL, "/var/lib/mysql", nil, true}, {engineMySQL, "/var/lib/mysql-files", nil, false}, {engineMySQL, "/etc/mysql/conf.d", nil, false},
		{enginePostgres, "/var/lib/postgresql", nil, true}, {enginePostgres, "/var/lib/postgresql/data", nil, true},
		{enginePostgres, "/data", custom, true}, {enginePostgres, "/data/pg", custom, true}, {enginePostgres, "/docker-entrypoint-initdb.d", custom, false},
	}
	for _, tc := range cases {
		if got := isDatabaseFolder(tc.engine, tc.env, tc.folder); got != tc.want {
			t.Errorf("%s %s: got %v", tc.engine, tc.folder, got)
		}
	}
}

func TestJournalPutsBackWhatWasReplaced(t *testing.T) {
	root := t.TempDir()
	backupsDir := globals.BACKUPS_DIR
	globals.BACKUPS_DIR = filepath.Join(root, "backups")
	t.Cleanup(func() { globals.BACKUPS_DIR = backupsDir })
	write := func(dir, content string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f"), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(dir string) string {
		data, _ := os.ReadFile(filepath.Join(dir, "f"))
		return string(data)
	}

	a, b, untouched := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
	write(a, "old a")
	write(b, "old b")
	write(untouched, "current")
	j := &journal{AppID: 1, AppPath: a, Restore: true}
	for _, dir := range []string{a, b} {
		if err := j.replace(dir); err != nil {
			t.Fatal(err)
		}
	}
	write(a, "new a") // b was not restored yet
	// The panel stopped after noting the next folder, but before moving it
	j.Replaced = append(j.Replaced, untouched)

	for range 2 { // a second try after an interrupted rollback changes nothing
		if err := j.putBack(); err != nil {
			t.Fatal(err)
		}
		if read(a) != "old a" || read(b) != "old b" || read(untouched) != "current" {
			t.Fatalf("got %q, %q, %q", read(a), read(b), read(untouched))
		}
	}

	write(a+asideSuffix, "from an earlier restore")
	if err := j.replace(a); err == nil || read(a) != "old a" {
		t.Errorf("data of an earlier restore would be overwritten: %v", err)
	}
}

func TestNormalizeSettings(t *testing.T) {
	valid := func() settings {
		return settings{S3: s3Settings{Enabled: true, Endpoint: " s3.example.com/ ", Bucket: "backups", Folder: "/servers/one/", AccessKey: "a", SecretKey: "s"}}
	}
	s := valid()
	if err := s.normalize(); err != nil || s.S3.Endpoint != "https://s3.example.com" || s.S3.Folder != "servers/one" {
		t.Errorf("got %+v, %v", s.S3, err)
	}
	for name, change := range map[string]func(*settings){
		"no storage":           func(s *settings) { s.S3.Enabled = false },
		"endpoint with path":   func(s *settings) { s.S3.Endpoint = "https://s3.example.com/bucket" },
		"other protocol":       func(s *settings) { s.S3.Endpoint = "ftp://s3.example.com" },
		"missing endpoint":     func(s *settings) { s.S3.Endpoint = "" },
		"folder outside":       func(s *settings) { s.S3.Folder = "../other" },
		"bucket with a folder": func(s *settings) { s.S3.Bucket = "a/b" },
		"missing secret":       func(s *settings) { s.S3.SecretKey = " " },
	} {
		s := valid()
		change(&s)
		if err := s.normalize(); err == nil {
			t.Errorf("%s: accepted %+v", name, s)
		}
	}
}

// A download that breaks off must not look complete.
func TestAbortConnection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/", func(c *gin.Context) {
		_, _ = c.Writer.WriteString("half of the file")
		c.Writer.Flush()
		abortConnection(c)
	})
	server := httptest.NewServer(r)
	defer server.Close()
	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if data, err := io.ReadAll(resp.Body); err == nil {
		t.Errorf("the broken download ended normally after %q", data)
	}
}
