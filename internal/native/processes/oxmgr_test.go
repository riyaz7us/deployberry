package processes

import (
	"strings"
	"testing"
)

func TestOxmgrName(t *testing.T) {
	for _, name := range []string{"my-app", "My_App2", "3"} {
		if got := oxmgrName(name); got != name {
			t.Errorf("oxmgrName(%q) = %q, want it unchanged", name, got)
		}
	}

	if got := oxmgrName("  "); got != "" {
		t.Errorf("blank name = %q, want empty", got)
	}

	// "all" would address every process.
	for _, name := range []string{"all", "My App", "a/b.json", "'; rm -rf /", "ü"} {
		got := oxmgrName(name)
		if got == "all" || !oxmgrNamePattern.MatchString(got) {
			t.Errorf("oxmgrName(%q) = %q is not a safe oxmgr name", name, got)
		}
		if again := oxmgrName(got); again != got {
			t.Errorf("oxmgrName is not stable: %q became %q", got, again)
		}
	}

	if oxmgrName("My App") == oxmgrName("My-App") {
		t.Error("different app names share one process name")
	}
}

func TestWrapCommand(t *testing.T) {
	tests := map[string]string{
		"server.js":               "node server.js",
		"dist/main.mjs --port 80": "node dist/main.mjs --port 80",
		"node index.js":           "node index.js",
		"npm run start":           "npm run start",
		"PORT=1 server.js":        "PORT=1 server.js",
		"bench start":             "bench start",
	}
	for in, want := range tests {
		if got := wrapCommand(in); !strings.HasSuffix(got, "; "+want+"'") {
			t.Errorf("wrapCommand(%q) = %q, want it to run %q", in, got, want)
		}
	}
}

func TestBuildStartCommandKeepsArguments(t *testing.T) {
	c := ProcessConfig{Script: "server.js", Args: []string{"--port", "8000", "a b; ls"}}
	if got, want := c.buildStartCommand(), "server.js '--port' '8000' 'a b; ls'"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestParseAndDisplayProcess(t *testing.T) {
	out := `[{"id":1,"name":"web","command":"bash","args":["-c","` + envPrefix() + `node index.js"],` +
		`"cwd":"/srv/web","env":{},"pid":42,"status":"running","cpu_percent":1.5,"memory_bytes":1048576,` +
		`"last_started_at":1700000000,"last_error":null}]`
	list, err := parseProcessList(out + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || *list[0].PID != 42 || list[0].Status != "running" || list[0].MemoryBytes != 1048576 {
		t.Fatalf("unexpected process: %+v", list)
	}
	if got := displayCommand(list[0]); got != "node index.js" {
		t.Errorf("displayCommand = %q", got)
	}

	if _, err := parseProcessList("daemon error"); err == nil {
		t.Error("expected an error for non-JSON output")
	}
}
