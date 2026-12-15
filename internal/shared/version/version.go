// Package version says which DeployBerry build is running and what its API supports, so that an
// orchestrator can use only the features the agent has (GET /api/version).
package version

// Version is the build's version, set when building:
//
//	go build -ldflags "-X github.com/riyaz7us/deployberry/internal/shared/version.Version=1.4.0"
var Version = "dev"

// Features lists the API features that orchestrators may rely on. Its strings never change
// meaning; a new feature adds a string.
var Features = []string{
	"install-returns-app", // the install answers with the app it created, also when it fails after that
	"logs-stream",         // GET /api/applications/:id/logs/stream, and ?service= on the logs
}
