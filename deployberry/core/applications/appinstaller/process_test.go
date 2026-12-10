package appinstaller

import (
	"testing"

	"deployberry/core/applications/appinstaller/manifest"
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
		{"no manifest", nil, false, true},
		{"no manifest, user keeps data", nil, true, false},
	}
	for _, tt := range tests {
		if got := shouldDropDatabase(tt.m, tt.keepData); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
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
