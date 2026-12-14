package appinstaller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/riyaz7us/deployberry/internal/native/appinstaller/manifest"
)

func TestShouldDropDatabase(t *testing.T) {
	drop := &manifest.Manifest{Delete: manifest.DeleteConfig{DropDatabase: true}}
	optOut := &manifest.Manifest{}

	tests := []struct {
		name     string
		m        *manifest.Manifest
		keepData bool
		want     bool
	}{
		{"manifest drops", drop, false, true},
		{"user keeps data", drop, true, false},
		{"manifest opts out", optOut, false, false},
		{"no manifest", nil, false, false},
		{"no manifest, user keeps data", nil, true, false},
	}
	for _, tt := range tests {
		if got := shouldDropDatabase(tt.m, tt.keepData); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestShouldRemoveFiles(t *testing.T) {
	remove := &manifest.Manifest{Delete: manifest.DeleteConfig{RemoveFiles: true}}
	if !shouldRemoveFiles(remove, false) {
		t.Error("files should be removed when the manifest says so")
	}
	if shouldRemoveFiles(remove, true) || shouldRemoveFiles(nil, false) || shouldRemoveFiles(&manifest.Manifest{}, false) {
		t.Error("files must be kept on request, without a manifest, or when it opts out")
	}
}

func TestWebProxyDomain(t *testing.T) {
	vars := map[string]string{"SITE_DOMAIN": " shop.example.com "}
	if got, err := webProxyDomain("{SITE_DOMAIN}", vars); err != nil || got != "shop.example.com" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "../../etc/passwd", "a.com/../b", "a.com; rm -rf /", "a.com\nserver {", "{MISSING}"} {
		if _, err := webProxyDomain(bad, vars); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestExecStepRejectsBeforeRunning(t *testing.T) {
	if _, err := ExecStep(nil, manifest.Step{Name: "typo"}, nil); err == nil {
		t.Error("a step without an action must fail")
	}
	// With a valid domain this would run the script; the bad domain must stop it first.
	marker := filepath.Join(t.TempDir(), "ran")
	step := manifest.Step{Run: "touch " + marker, DeleteWebProxy: "../../etc/passwd"}
	if _, err := ExecStep(nil, step, map[string]string{}); err == nil || !strings.Contains(err.Error(), "invalid domain") {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("script ran despite the invalid domain")
	}
}

func TestProcessNameAndCommand(t *testing.T) {
	vars := map[string]string{"APP_NAME": "shop", "ENTRY_POINT": "server.js"}
	m := &manifest.Manifest{Process: manifest.Process{Name: "{APP_NAME}-web", Start: "{ENTRY_POINT}"}}

	if got := processName(m, vars); got != "shop-web" {
		t.Errorf("processName = %q", got)
	}
	if got := processName(nil, vars); got != "shop" {
		t.Errorf("processName without manifest = %q", got)
	}
	if got := processStartCommand(m, vars); got != "server.js" {
		t.Errorf("processStartCommand = %q", got)
	}
}

func TestProcessActionAcceptsOldKey(t *testing.T) {
	if got := (manifest.Step{Pmc: "restart app"}).ProcessAction(); got != "restart app" {
		t.Errorf("pmc key ignored: %q", got)
	}
	if got := (manifest.Cmd{Oxmgr: "stop app", Pmc: "start app"}).AsStep().ProcessAction(); got != "stop app" {
		t.Errorf("oxmgr key should win: %q", got)
	}
}

func TestUnknownProcessActionFails(t *testing.T) {
	if _, err := ExecuteProcessAction(nil, "explode app", map[string]string{}); err == nil {
		t.Error("expected an error for an unknown action")
	}
}
