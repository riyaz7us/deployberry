package containerapps

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
)

func TestEnvFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := map[string]string{
		"PLAIN": "value", "EMPTY": "", "SPACES": "two words", "QUOTE": `say "hi"`,
		"LINES": "a\nb", "URL": "postgres://u:p@db/x?a=b",
	}
	if err := writeEnvFile(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := readEnvFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSettingsSurviveUpdate(t *testing.T) {
	m := &manifest.Manifest{Variables: []manifest.Variable{
		{Key: "PREFIX", Default: "wp_"}, {Key: "SECRET", Generate: true},
	}}
	user := installVars(m, InstallRequest{
		EnvContent: "FROM_ENV=1\nHOST_PORT=1\nCOMPOSE_PROJECT_NAME=other",
		Vars:       map[string]string{"FORM": "2", "SECRET": ""},
		Profiles:   " worker ",
	})
	generateSecrets(m, user, nil)
	if len(user["SECRET"]) < 20 {
		t.Errorf("no secret was generated: %q", user["SECRET"])
	}

	app := &repository.Application{Path: "/opt/apps/shop", Title: "shop", DeployMethod: "git"}
	ca := &repository.ContainerApp{HostPort: 9001, ProjectName: "shop-abc123", GitRepo: "repo", GitBranch: "main", SettingsSaved: true}
	vars := composeVars(app, ca, user)
	for k, want := range map[string]string{
		"FROM_ENV": "1", "FORM": "2", "PREFIX": "wp_", "COMPOSE_PROFILES": "worker",
		"HOST_PORT": "9001", "DEPLOYMENT_METHOD": "git", "GIT_REPO": "repo", projectNameVar: "shop-abc123",
	} {
		if vars[k] != want {
			t.Errorf("%s = %q, want %q", k, vars[k], want)
		}
	}
}

// Apps from before all settings were stored get the missing ones from their .env file.
func TestStoredVarsOfOldApp(t *testing.T) {
	dir := t.TempDir()
	err := writeEnvFile(dir, map[string]string{
		"APP_PATH": dir, "HOST_PORT": "9000", "PASTED": "yes", "FORM": "old", "GIT_REPO": "repo", "GIT_BRANCH": "dev",
	})
	if err != nil {
		t.Fatal(err)
	}
	app := &repository.Application{Path: dir, Variables: `{"FORM":"new"}`}
	ca := &repository.ContainerApp{HostPort: 9000}
	user, err := storedVars(app, ca)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"PASTED": "yes", "FORM": "new"}; !reflect.DeepEqual(user, want) {
		t.Errorf("got %v, want %v", user, want)
	}
	if ca.GitRepo != "repo" || ca.GitBranch != "dev" {
		t.Errorf("git settings were not recovered: %+v", ca)
	}
	// The project name must stay the one compose derives from the folder
	if name, set := composeVars(app, ca, user)[projectNameVar]; set {
		t.Errorf("old app got the project name %q and would lose its volumes", name)
	}
}

func TestProjectNames(t *testing.T) {
	valid := regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	for _, name := range []string{"shop", "My Shop", "_x_", "---"} {
		if got := newProjectName(name); !valid.MatchString(got) {
			t.Errorf("newProjectName(%q) = %q", name, got)
		}
	}
	// The name ends in a random suffix, so that two apps with the same name get separate projects
	if first, second := newProjectName("shop"), newProjectName("shop"); first == second {
		t.Error("two apps with the same name share a project")
	}
}

func TestReinstallOverKeptData(t *testing.T) {
	dir := t.TempDir()
	m := &manifest.Manifest{Variables: []manifest.Variable{{Key: "DB_PASSWORD", Generate: true}}}
	if err := writeEnvFile(dir, map[string]string{"APP_PATH": dir, projectNameVar: "shop-abc123", "DB_PASSWORD": "first"}); err != nil {
		t.Fatal(err)
	}
	kept, err := keptSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	generateSecrets(m, vars, kept)
	if got := projectNameFor("shop", kept); got != "shop-abc123" || vars["DB_PASSWORD"] != "first" {
		t.Errorf("kept data is not found again: project %q, password %q", got, vars["DB_PASSWORD"])
	}

	// An .env file that the panel did not write for this folder is not kept data
	if err := writeEnvFile(dir, map[string]string{projectNameVar: "foreign"}); err != nil {
		t.Fatal(err)
	}
	if kept, err := keptSettings(dir); err != nil || kept != nil {
		t.Errorf("foreign .env was taken for kept data: %v, %v", kept, err)
	}
}

func TestVolumes(t *testing.T) {
	paths, err := parseImageVolumes(`{"/var/lib/mysql":{},"/data/":{}}`)
	if err != nil || !reflect.DeepEqual(paths, []string{"/data", "/var/lib/mysql"}) {
		t.Errorf("got %v, %v", paths, err)
	}
	if paths, err := parseImageVolumes("null"); err != nil || len(paths) != 0 {
		t.Errorf("image without volumes: %v, %v", paths, err)
	}
	for _, bad := range []string{"data", "/", "/..", "/a:/b", "/a\"\n", "/a b"} {
		if _, err := cleanVolumePaths([]string{bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}

	m := buildCustomManifest(InstallRequest{Image: "x"}, []string{"/a/b", "/a-b", "/a/b"})
	for _, want := range []string{`- "data-a-b:/a/b"`, `- "data-a-b-2:/a-b"`, "\nvolumes:\n  data-a-b:\n  data-a-b-2:\n"} {
		if strings.Count(m.ComposeTemplate, want) != 1 {
			t.Errorf("%q is not in the compose file once:\n%s", want, m.ComposeTemplate)
		}
	}
	if m := buildCustomManifest(InstallRequest{Image: "x"}, nil); strings.Contains(m.ComposeTemplate, "volumes:") {
		t.Errorf("unexpected volumes:\n%s", m.ComposeTemplate)
	}
}

// The repository tracks the two files that the panel overwrites.
func TestPullSource(t *testing.T) {
	root := t.TempDir()
	origin, clone := filepath.Join(root, "origin"), filepath.Join(root, "clone")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(clone, name))
		return strings.TrimSpace(string(data))
	}

	if err := os.Mkdir(origin, 0755); err != nil {
		t.Fatal(err)
	}
	git(origin, "init", "-b", "main")
	write(origin, "docker-compose.yml", "v1")
	write(origin, ".env", "v1")
	write(origin, "app.txt", "v1")
	git(origin, "add", "-A")
	git(origin, "commit", "-m", "v1")
	git(root, "clone", origin, clone)

	write(clone, "docker-compose.yml", "panel")
	write(clone, ".env", "panel")
	write(origin, "docker-compose.yml", "v2")
	write(origin, "app.txt", "v2")
	git(origin, "commit", "-am", "v2")

	if err := pullSource(clone, "main"); err != nil {
		t.Fatal(err)
	}
	if got := read("app.txt"); got != "v2" {
		t.Errorf("new code was not pulled: %q", got)
	}

	// A failed pull leaves the running app's files in place
	write(clone, "docker-compose.yml", "panel")
	write(clone, ".env", "panel")
	if err := pullSource(clone, "missing-branch"); err == nil {
		t.Error("pulling a missing branch succeeded")
	}
	if read("docker-compose.yml") != "panel" || read(".env") != "panel" {
		t.Errorf("the panel's files were not restored: %q, %q", read("docker-compose.yml"), read(".env"))
	}
}
