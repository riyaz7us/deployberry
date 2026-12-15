// Command deployberry is the full panel: the container app API, the panel features and the web UI.
package main

import (
	"context"
	"os"

	"github.com/riyaz7us/deployberry/internal/cli"
	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/containerapps/backups"
	"github.com/riyaz7us/deployberry/internal/core"
	"github.com/riyaz7us/deployberry/internal/server"
	"github.com/riyaz7us/deployberry/internal/shared/webservers"
	"github.com/riyaz7us/deployberry/ui"
)

func main() {
	if len(os.Args) > 1 {
		cli.Run(os.Args[1])
		return
	}

	r, api := server.New()
	containerapps.RegisterRoutes(api)
	backups.RegisterRoutes(r, api)
	backups.Start()
	go webservers.MigrateCaddy() // from the Caddy system package to the container
	go containerapps.WatchStatus(context.Background())
	core.RegisterRoutes(api)
	ui.Serve(r)
	server.Run(r)
}
