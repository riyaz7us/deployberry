# Unused Backend Code

Backend code that nothing calls today: not the web UI, not the CLI, and not the API documented in
`developer.md`. It is kept on purpose because most of it is planned for later use. When you start
using an item, remove it from this list. When an item is no longer planned, delete the code.

Last checked: 2026-12-15.

## API routes with no caller

### Git operations: `POST /api/git/operation`, `GET /api/git/status`
- Handlers: `internal/core/files/git.go` (`executeGitOperation`, `getGitStatus`)
- Logic: `internal/shared/files/git.go`: `GetGitRepoStatus`, `GitForcePull`, `GitStash`,
  `GitApplyStash`, `GitResetHard`, `GitStatusCmd`, `GitLog`, `GitFetch`, `GitBranch`,
  `GitCheckout`, and the `GitStatus` type
- Still in use from that file: `ExecGit`, `FormatGitAuthError`, `GitClone`, `GitCloneTemp`,
  `GitPull` (app installs and updates) and `GetOrGenerateSSHKey` (`GET /api/git/ssh-key`)
- Before you expose this in the UI: the route accepts any path, so an authenticated caller can run
  `reset --hard` or `checkout` on any repository on the server. Limit it to app folders.

### Old registry actions: `POST /api/containerapps/registry/:slug/update`, `.../command`, `DELETE .../delete`
- Handlers: `internal/containerapps/handler.go` (`updateHandler`, `commandHandler`,
  `deleteHandler`, `findAppByPath`) and the `AppActionRequest` and `CommandRequest` types
- `/api/applications/:id/update`, `/command` and `DELETE /api/applications/:id` do the same jobs.
- Quirks: `:slug` is ignored, and the app is found by the `path` field in the request body.
  `commandHandler` does not take the app lock, unlike the `/applications` routes.

### App variables: `GET /api/applications/:id/config`, `PUT /api/applications/:id/config`
- Handlers: `internal/containerapps/apps.go` (`getApplicationConfig`, `updateApplication`) and the
  `ApplicationConfig` type
- Quirks: `PUT` ignores `:id` and finds the app by the `path` field in the body. It saves the
  variables but does not write them to the app or restart it.

## Exported functions with no caller

- `internal/shared/firewall/firewall.go`: `GetRulesByDirection`, `AllowPort`, `BlockPort`
- `internal/shared/files/git.go`: `PathExists`

## Data that is written but never read

- The `WebServer` model (`internal/shared/repository/sqlite.go`), migrated as the `web_servers`
  table. `internal/shared/webservers/install.go` updates it when Caddy is installed, started,
  stopped or uninstalled, but nothing reads it. Caddy's status comes from the system instead.

## Hook for apps outside Docker

- `OtherApps` and `AppProvider` (`internal/containerapps/otherapps.go`) let another release manage
  apps that do not run in Docker (the "legacy/native" release) through the `/applications` API.
  Only the `legacy/native` branch sets `OtherApps`; on master nothing does. Without it, apps that
  do not run in Docker are only listed.
- Code that depends on it: `Application.InDocker` (`internal/shared/repository/apps.go`),
  `loadApp`'s `managedOnly` check and `nativeAppError` in `internal/containerapps/apps.go`, and the
  `process_manager` field that `ui/pages/applications/[id].vue` shows.
