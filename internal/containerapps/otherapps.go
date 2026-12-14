package containerapps

import (
	"github.com/riyaz7us/deployberry/internal/shared/repository"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
)

// AppInfo describes an application for GET /api/applications/:id.
type AppInfo struct {
	Description    string
	Webserver      string
	ProcessManager string
	Commands       map[string]interface{} // label, run and args per command key
}

// AppProvider manages applications that do not run in Docker through the same /applications API.
// This release sets none, so those apps are only listed. A release that adds another kind of app
// (such as legacy/native) sets OtherApps at startup.
type AppProvider interface {
	Describe(app *repository.Application) AppInfo
	// Run executes a lifecycle action (start, stop, restart) or a command defined for the app.
	Run(app *repository.Application, command string, args map[string]string) (string, error)
	Update(app *repository.Application) (string, error)
	// Delete removes the app and returns a message for the user.
	Delete(app *repository.Application, keepData bool) (string, error)
	Logs(app *repository.Application, lines string) (string, error)
	EditableFiles(app *repository.Application) ([]string, error)
	WebConfig(app *repository.Application) (webservers.WebConfig, error)
}

// OtherApps handles every application whose runtime is not Docker. Nil means none are managed.
var OtherApps AppProvider
