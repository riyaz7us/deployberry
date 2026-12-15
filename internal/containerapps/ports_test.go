package containerapps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBindPorts(t *testing.T) {
	tests := []struct {
		name, compose string
		local         bool
		want          string
	}{
		{"short syntax, local", "services:\n  app:\n    ports:\n      - \"9001:80\"\n", true,
			"services:\n  app:\n    ports:\n      - \"127.0.0.1:9001:80\"\n"},
		{"all interfaces become local", "services:\n  app:\n    ports:\n      - 0.0.0.0:9001:80/tcp\n", true,
			"services:\n  app:\n    ports:\n      - 127.0.0.1:9001:80/tcp\n"},
		{"public again", "services:\n  app:\n    ports:\n      - \"127.0.0.1:9001:80\"\n", false,
			"services:\n  app:\n    ports:\n      - \"9001:80\"\n"},
		{"long syntax, local", "services:\n  app:\n    ports:\n      - target: 80\n        published: \"9001\"\n", true,
			"services:\n  app:\n    ports:\n      - target: 80\n        published: \"9001\"\n        host_ip: 127.0.0.1\n"},
		{"long syntax, public", "services:\n  app:\n    ports:\n      - target: 80\n        published: 9001\n        host_ip: 127.0.0.1\n", false,
			"services:\n  app:\n    ports:\n      - target: 80\n        published: 9001\n"},
		{"other ports stay", "services:\n  db:\n    ports:\n      - \"5432:5432\"\n", true,
			"services:\n  db:\n    ports:\n      - \"5432:5432\"\n"},
		{"an address the template chose stays", "services:\n  app:\n    ports:\n      - \"10.0.0.5:9001:80\"\n", true,
			"services:\n  app:\n    ports:\n      - \"10.0.0.5:9001:80\"\n"},
		{"unchanged files keep their formatting", "services:\n    app:\n        ports: [\"9001:80\"] # web\n", false,
			"services:\n    app:\n        ports: [\"9001:80\"] # web\n"},
		{"invalid YAML stays", "services: [\n", true, "services: [\n"},
	}
	for _, tt := range tests {
		if got := bindPorts(tt.compose, "9001", tt.local); got != tt.want {
			t.Errorf("%s:\ngot\n%s\nwant\n%s", tt.name, got, tt.want)
		}
	}
}

func TestPublicPort(t *testing.T) {
	dir := t.TempDir()
	write := func(compose string) {
		if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte(compose), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("services:\n  app:\n    ports:\n      - \"9001:80\"\n")
	if !publicPort(dir, 9001) {
		t.Error("9001:80 is public")
	}
	write("services:\n  app:\n    ports:\n      - \"127.0.0.1:9001:80\"\n")
	if publicPort(dir, 9001) {
		t.Error("127.0.0.1:9001:80 is not public")
	}
	if publicPort(t.TempDir(), 9001) {
		t.Error("an app without a compose file publishes nothing")
	}
}
