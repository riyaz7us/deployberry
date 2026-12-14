package native

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/native/appinstaller"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
)

// nativeApps manages apps installed by the native installer through master's /applications API.
type nativeApps struct{}

var _ containerapps.AppProvider = nativeApps{}

func (nativeApps) Describe(app *repository.Application) containerapps.AppInfo {
	m, err := appinstaller.FetchManifest(app.Provider)
	if err != nil {
		return containerapps.AppInfo{
			Description:    "Native application (manifest offline or missing)",
			Webserver:      "unknown",
			ProcessManager: "unknown",
		}
	}
	commands := make(map[string]interface{}, len(m.Commands))
	for key, cmd := range m.Commands {
		commands[key] = map[string]interface{}{
			"label": cmd.Label,
			"run":   cmd.Run,
			"args":  cmd.Args,
		}
	}
	return containerapps.AppInfo{
		Description:    m.Description,
		Webserver:      m.Webserver.Mode,
		ProcessManager: m.Process.Manager,
		Commands:       commands,
	}
}

func (nativeApps) Run(app *repository.Application, command string, args map[string]string) (string, error) {
	m, err := appinstaller.FetchManifest(app.Provider)
	if err != nil {
		return "", fmt.Errorf("failed to fetch manifest: %w", err)
	}
	vars := appinstaller.BuildAppVars(app)
	for k, v := range args {
		vars[k] = v
	}
	return appinstaller.RunCommand(m, command, vars)
}

// Update runs the manifest's update steps, or its "update" command when it has no steps.
func (nativeApps) Update(app *repository.Application) (string, error) {
	m, err := appinstaller.FetchManifest(app.Provider)
	if err != nil {
		return "", fmt.Errorf("failed to fetch manifest: %w", err)
	}
	vars := appinstaller.BuildAppVars(app)

	if len(m.Update) > 0 || m.Hooks.PreUpdate != "" || m.Hooks.PostUpdate != "" {
		steps, err := appinstaller.RunUpdate(m, vars)
		if err != nil {
			return "", err
		}
		var outputs []string
		for _, s := range steps {
			if s.Output != "" {
				outputs = append(outputs, fmt.Sprintf("[%s]: %s", s.Name, s.Output))
			}
		}
		return strings.Join(outputs, "\n"), nil
	}
	if _, ok := m.Commands["update"]; ok {
		return appinstaller.RunCommand(m, "update", vars)
	}
	return "", fmt.Errorf("no update steps or update command defined in manifest")
}

func (nativeApps) Delete(app *repository.Application, keepData bool) (string, error) {
	return appinstaller.DeleteNativeAppInternal(app, keepData)
}

func (nativeApps) Logs(app *repository.Application, lines string) (string, error) {
	m, err := appinstaller.FetchManifest(app.Provider)
	if err != nil {
		return "", fmt.Errorf("failed to fetch manifest: %w", err)
	}
	vars := appinstaller.BuildAppVars(app)
	if lines != "" {
		vars["LINES"] = lines
	}
	return appinstaller.RunCommand(m, "logs", vars)
}

func (nativeApps) EditableFiles(app *repository.Application) ([]string, error) {
	m, err := appinstaller.FetchManifest(app.Provider)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch manifest: %w", err)
	}
	return m.EditableFiles, nil
}

func (nativeApps) WebConfig(app *repository.Application) (webservers.WebConfig, error) {
	m, err := appinstaller.FetchManifest(app.Provider)
	if err != nil {
		return webservers.WebConfig{}, fmt.Errorf("failed to fetch manifest: %w", err)
	}
	vars := make(map[string]string)
	if app.Variables != "" {
		_ = json.Unmarshal([]byte(app.Variables), &vars)
	}
	return appinstaller.BuildWebConfig(m, app.Path, app.Domain, vars), nil
}
