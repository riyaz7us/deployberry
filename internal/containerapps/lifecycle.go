package containerapps

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strconv"

	"github.com/riyaz7us/deployberry/internal/containerapps/manifest"
	"github.com/riyaz7us/deployberry/internal/shared/docker"
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/shell"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
)

// getContainerAppContext loads ContainerApp metadata, manifest, and template variables for an application
func getContainerAppContext(app *repository.Application) (*repository.ContainerApp, *manifest.Manifest, map[string]string, error) {
	containerApp, err := repository.FindContainerApp(app.ID)
	if err != nil {
		return nil, nil, nil, err
	}

	var m *manifest.Manifest
	if app.Provider == "custom" {
		// Custom apps installed before templates were stored have only the substituted compose file
		if m = storedTemplate(containerApp); m == nil {
			m = &manifest.Manifest{ComposeTemplate: containerApp.ComposeFile}
		}
	} else {
		m, err = FetchManifest(app.Provider)
		if err != nil {
			return nil, nil, nil, err
		}
	}

	userVars, err := storedVars(app, containerApp)
	if err != nil {
		return nil, nil, nil, err
	}
	applyDefaults(m, userVars)

	return containerApp, m, composeVars(app, containerApp, userVars), nil
}

// deleteContainerApp cleans up a container application.
// It deliberately avoids loading the manifest so apps remain deletable even if their manifest is unavailable.
// With keepData, the containers are removed but volumes, files and web configs stay.
func deleteContainerApp(app *repository.Application, keepData bool) error {
	db := repository.GetDB()
	containerApp, err := repository.FindContainerApp(app.ID)
	hasContainerApp := err == nil

	var unnamed []string
	if !keepData {
		unnamed = unnamedVolumes(app)
	}

	// 1. Run compose down and host files removal
	if err := RunDelete(app.Path, keepData); err != nil {
		return err // keep the record, so that the app can still be managed and deleted again
	}

	for _, name := range unnamed {
		if res := shell.ExecuteCommand("docker volume rm -f " + shell.EscapeShellArg(name)); !res.Success {
			log.Printf("[delete] Volume %s of %s was left: %s", name, app.Title, res.Output)
		}
	}

	// 2. Drop the web server config (this reloads Caddy)
	if app.Domain != "" && !keepData {
		webservers.DeleteWebConfig(app.Domain)
	}

	// 3. Remove GORM records
	if hasContainerApp {
		db.Delete(containerApp)
	}
	db.Where("application_id = ?", app.ID).Delete(&repository.BackupSchedule{})
	if err := db.Delete(app).Error; err != nil {
		return errs.Wrap(err, "Failed to remove the application record")
	}
	containerStates.remove(app.ID)
	statusChanges.Notify()

	return nil
}

// unnamedVolumes returns the app's volumes that docker named itself. "compose down -v" removes them
// only until the first update: containers that are recreated get them by name, like someone else's.
func unnamedVolumes(app *repository.Application) []string {
	ctx, cancel := context.WithTimeout(context.Background(), dockerTimeout)
	defer cancel()
	containers, err := AppContainers(ctx, app)
	if err != nil {
		return nil // docker is not available, then nothing else is removed either
	}
	var names []string
	for _, c := range containers {
		for _, m := range c.Mounts {
			if m.Type != "volume" || slices.Contains(names, m.Name) {
				continue
			}
			if v, err := dockerClient.Volume(ctx, m.Name); err == nil {
				if _, anonymous := v.Labels[docker.LabelAnonymous]; anonymous {
					names = append(names, m.Name)
				}
			}
		}
	}
	return names
}

// updateContainerApp executes update steps for container applications
func updateContainerApp(app *repository.Application) ([]StepResult, error) {
	db := repository.GetDB()
	containerApp, m, vars, err := getContainerAppContext(app)
	if err != nil {
		return nil, err
	}

	// The template may have gained generated variables. From here on, the database has all settings:
	// save them before .env is rewritten.
	generateSecrets(m, vars, nil)
	varsJSON, err := json.Marshal(withoutSystemVars(vars))
	if err != nil {
		return nil, errs.Wrap(err, "Failed to encode the app's variables")
	}
	app.Variables = string(varsJSON)
	if err := db.Model(app).Update("variables", app.Variables).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to save the app's variables")
	}
	containerApp.SettingsSaved = true

	// Persist a resolved snapshot of the compose template for reference, and the template itself
	containerApp.ComposeFile = shell.SubstituteVars(m.ComposeTemplate, vars)
	containerApp.Template = templateYAML(m)
	if err := db.Save(containerApp).Error; err != nil {
		return nil, errs.Wrap(err, "Failed to save the updated compose file")
	}

	// RunLifecycle performs its own single substitution from the raw template
	return RunLifecycle(m, m.ComposeTemplate, vars, containerApp.ContainerName, true)
}

// runContainerAppCommand runs a command inside a container app
func runContainerAppCommand(app *repository.Application, commandName string, commandArgs map[string]string) (string, error) {
	containerApp, m, vars, err := getContainerAppContext(app)
	if err != nil {
		return "", err
	}

	cmdString := ""
	targetService := containerApp.ContainerName

	if m.Commands != nil {
		if cmd, exists := m.Commands[commandName]; exists {
			cmdString = cmd.Run
			if cmd.Service != "" {
				targetService = cmd.Service
			}
		}
	}

	if cmdString == "" {
		cmdString = commandName
	}

	// Add invocation arguments
	for k, v := range commandArgs {
		vars[k] = v
	}

	cmdString = shell.SubstituteVars(cmdString, vars)
	res := ExecuteInContainer(app.Path, targetService, cmdString)
	if !res.Success {
		return res.Output, fmt.Errorf("Failed to run the command %s: %w", commandName, res.Error)
	}

	return res.Output, nil
}

// containerAppLogs retrieves the logs of a container application, or of one of its services
func containerAppLogs(app *repository.Application, tailLines, service string) (string, error) {
	tail := ""
	if n, err := strconv.Atoi(tailLines); err == nil && n > 0 {
		tail = fmt.Sprintf(" --tail %d", n)
	}
	if service != "" {
		tail += " " + shell.EscapeShellArg(service)
	}
	cmdStr := fmt.Sprintf("cd %s && %s logs%s", shell.EscapeShellArg(app.Path), GetComposeCmd(), tail)
	res := shell.ExecuteCommand(cmdStr)
	if !res.Success {
		return res.Output, fmt.Errorf("Failed to fetch the container logs: %w", res.Error)
	}
	return res.Output, nil
}

// RunContainerLifecycleCommand runs start/stop/restart for a container application
func RunContainerLifecycleCommand(app *repository.Application, action string) (string, error) {
	switch action {
	case "start", "stop", "restart":
	default:
		return "", fmt.Errorf("unsupported lifecycle command: %s", action)
	}

	dir := shell.EscapeShellArg(app.Path)
	composeCmd := GetComposeCmd()
	res := shell.ExecuteCommand(fmt.Sprintf("cd %s && %s %s", dir, composeCmd, action))

	// A removed stack cannot be started directly; create it instead
	if !res.Success && action == "start" {
		res = shell.ExecuteCommand(fmt.Sprintf("cd %s && %s up -d --build", dir, composeCmd))
	}
	if !res.Success {
		return res.Output, fmt.Errorf("Failed to %s the containers: %w", action, res.Error)
	}
	return res.Output, nil
}
