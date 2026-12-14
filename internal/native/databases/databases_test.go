package databases

import (
	"testing"

	"github.com/riyaz7us/deployberry/internal/native/system/manifest"
)

func TestParseVersion(t *testing.T) {
	tests := []struct{ db, output, want string }{
		{"mysql", "mysql  Ver 8.4.6 for Linux on x86_64 (MySQL Community Server - GPL)", "8.4.6"},
		{"mariadb", "mariadb  Ver 15.1 Distrib 10.11.14-MariaDB, for debian-linux-gnu (x86_64) using  EditLine wrapper", "10.11.14"},
		{"mariadb", "mariadb from 11.8.5-MariaDB, client 15.2 for debian-linux-gnu (x86_64)", "11.8.5"},
		{"postgres", "psql (PostgreSQL) 17.6 (Ubuntu 17.6-1.pgdg24.04+1)", "17.6"},
		{"redis", "Redis server v=7.4.5 sha=00000000:0 malloc=jemalloc-5.3.0 bits=64", "7.4.5"},
		{"mongodb", "db version v8.0.13", "8.0.13"},
		{"sqlite", "3.45.1 2024-01-30 16:01:20", "3.45.1"},
		{"mysql", "unknown", ""},
	}
	for _, tt := range tests {
		if got := parseVersion(tt.db, tt.output); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.db, got, tt.want)
		}
	}
}

func TestIsRelease(t *testing.T) {
	if !isRelease("11.8.5", "11.8") || !isRelease("17.6", "17") || !isRelease("8.4", "8.4") {
		t.Error("a release must belong to its series")
	}
	if isRelease("11.80.1", "11.8") || isRelease("10.11.14", "12.3") {
		t.Error("a release must not belong to another series")
	}
}

func TestManifestsRender(t *testing.T) {
	for _, db := range []string{"mysql", "mariadb", "postgres", "redis", "mongodb", "sqlite"} {
		m, err := manifest.LoadAndRender(db+".yaml", map[string]interface{}{"Version": "1.2", "Password": "a", "CurrentPassword": ""})
		if err != nil {
			t.Fatalf("%s: %v", db, err)
		}
		if len(m.Versions) == 0 {
			t.Errorf("%s offers no versions", db)
		}
		for _, repo := range m.Repositories {
			if repo.Name == "" || repo.Key == "" {
				t.Errorf("%s: repository %s has no name or key", db, repo.URL)
			}
		}
	}
}
