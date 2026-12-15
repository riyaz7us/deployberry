// Command deployberry-agent is the API for orchestrators: the same API as the panel, native apps
// included, without the web UI. It needs a login like the panel (see deployberry register-agent).
package main

import (
	"context"
	"os"

	"github.com/riyaz7us/deployberry/internal/cli"
	"github.com/riyaz7us/deployberry/internal/containerapps"
	"github.com/riyaz7us/deployberry/internal/containerapps/backups"
	"github.com/riyaz7us/deployberry/internal/core"
	"github.com/riyaz7us/deployberry/internal/native"
	"github.com/riyaz7us/deployberry/internal/server"
)

func main() {
	if len(os.Args) > 1 {
		cli.Run(os.Args[1])
		return
	}

	r, api := server.New()
	native.Init() // legacy/native
	containerapps.RegisterRoutes(api)
	backups.RegisterRoutes(r, api)
	backups.Start()
	go containerapps.WatchStatus(context.Background())
	core.RegisterRoutes(api)
	native.RegisterRoutes(api) // legacy/native
	server.Run(r)
}
