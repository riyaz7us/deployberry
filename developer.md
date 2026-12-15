# Developer Documentation & API Reference

This document outlines the architecture, layout, and API endpoints implemented in the DeployBerry workspace.

---

## 🏗️ Architecture Layout

The repository is one Go module, `github.com/riyaz7us/deployberry`:

```
cmd/
  deployberry/          the full panel: container apps, server features, web UI
  deployberry-agent/    the API for orchestrators: the same API, without the web UI
internal/
  server/               startup, HTTP engine, login and the authenticated /api group
  cli/                  CLI commands (install, register, register-agent, ...)
  containerapps/        Docker Compose apps: registry, install, lifecycle, /applications API
  containerapps/backups/  backup and restore of these apps
  core/                 server features: file manager, firewall, Caddy (proxy), server stats
  shared/               config, panel database, shell, files, firewall, Caddy install and sites,
                        Docker Engine API client, live data, restic
ui/                     Nuxt app; ui.go embeds and serves its generated dist/
```

Dependencies point one way: `cmd` → `server`, `core`, `containerapps` → `shared`. `shared` has no HTTP handlers, and `containerapps` does not depend on `core`, so apps work without the server features. `internal/layering_test.go` fails when an import breaks these rules. Each `main.go` lists exactly what its binary serves; there are no build tags.

---

## 🛠️ Compilation & Manual Builds

### 1. Build the Full Panel
Build the UI first: the binary embeds `ui/dist`.
```bash
make ui backend

# or directly
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -buildvcs=false -o bin/deployberry-linux-amd64 ./cmd/deployberry
```

### 2. Build the Orchestrator Agent
The same API as the full panel, including the file manager, firewall and Caddy, without the web UI:
```bash
make agent

# or directly
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -buildvcs=false -o bin/deployberry-agent-linux-amd64 ./cmd/deployberry-agent
```

### 3. Tests
```bash
make test
```

The agent has no UI, but its API needs a login like the full panel, and a login has access to the whole API: create a user with `deployberry register`, get a token from `POST /api/login` and send it as `Authorization: Bearer <token>`. `deployberry register-agent` issues a token for an orchestrator.

### 4. Running in Development
Development needs Linux or WSL with Go, `make`, `sudo`, `curl` and `git`, and Docker with the Compose plugin to run apps. Prepare the machine once:
```bash
make dev-setup
```
This runs `scripts/dev-setup.sh`, which creates the `panel_apps` user that apps run as, writes `/etc/deployberry/env.sh` and clones `deployberry-manifests` if it is missing. It does not install the panel itself. Running it again is safe.

With `ENV=dev`, the panel keeps its data in `.dev/` and reads app templates from `deployberry-manifests/containerapps/` instead of GitHub. The Makefile sets it for you.

To run the server without compiling to a binary:

**Option 1: Using the root Makefile (Recommended)**
```bash
# To run the complete unified panel
make run

# To run only the orchestrator agent
make run-agent

# To run the UI with hot reload (needs `pnpm install` in ui/, and the API addresses from .env.example in ui/.env)
make run-ui
```

**Option 2: Running directly via Go CLI (as root, from the repository root)**
```bash
# Run the complete unified panel
ENV=dev go run ./cmd/deployberry

# Run only the orchestrator agent
ENV=dev go run ./cmd/deployberry-agent
```

---

## 🔌 API Documentation

All API endpoints are prefixed with `/api` and require authorization (using the `authMiddleware`) unless specified as public.

### ⚠️ Errors

A failed request answers with an HTTP error status and this body:
```json
{
  "success": false,
  "error": "Failed to create the backup record",
  "details": {
    "cause": "Failed to create the backup record: database is locked",
    "stack": [
      "containerapps/backups.newRecord (create.go:73)",
      "containerapps/backups.queueBackup (create.go:47)",
      "containerapps/backups.createHandler (handlers.go:119)"
    ]
  }
}
```
- `error` says what failed, for the user. The UI shows only this.
- `details` is for developers: `cause` is the whole chain of errors, and `stack` is where the first one was made, newest call first. It is left out when it adds nothing to `error`, such as for invalid input. The UI writes it to the browser console.
- Some endpoints add fields, such as the `steps` of an installation.
- Endpoints that work without a login (`/api/login` and backup downloads) send no `details`. The server logs them instead.

Every error the server answers with status 500 or more is also logged, with its stack.

In the backend, `internal/shared/errs` makes these errors (see its package comment):
- `errs.Wrap(err, "Failed to ...")` where an error comes from outside the program: the database, a file, a command, Docker. The message names what failed. It replaces the top-level message, and the original error goes to `details`.
- `fmt.Errorf("...: %w", err)` where the user needs the cause's own message too, such as a validation error or the reason a command gives.
- `errs.Respond`, `errs.Fail` and `errs.RespondPublic` send the response. `errs.Log` logs an error with its stack, for background jobs.

### 🔐 Authentication

#### `POST /api/login` (Public)
Authenticates a user and starts a session.
- **Request Body**:
  ```json
  {
    "username": "admin",
    "password": "password"
  }
  ```
- **Response**:
  ```json
  {
    "success": true,
    "token": "JWT_TOKEN_STRING"
  }
  ```

#### `GET /api/logged-in`
Verifies authorization session validity.
- **Response**: `200 OK` (with authorization confirmation).

#### `GET /api/version`
The build's version and the API features it supports, so that an orchestrator uses only what the agent has. Agents older than this route answer `404`.
- **Response**:
  ```json
  { "success": true, "version": "1.4.0", "features": ["install-returns-app"] }
  ```
- `version` is set at build time (`make agent VERSION=1.4.0`; the Makefile uses `git describe` by default) and is `"dev"` when unset.
- `features` are stable strings, listed in `internal/shared/version`. A new feature adds one; a string never changes meaning.

| Feature | Meaning |
|---|---|
| `install-returns-app` | `POST /api/containerapps/registry/:slug/install` answers with the `app` it created |
| `logs-stream` | `GET /api/applications/:id/logs/stream`, and `?service=` on the logs |
| `caddy-docker` | Caddy runs in Docker; `GET /api/caddy/status` has `mode` and `error` |
| `bind-local` | Apps with a domain publish their port on 127.0.0.1 only; apps have `public_port` |
| `install-conflicts` | The install answers `409` for a domain or folder that another app uses |
| `update-steps-on-failure` | A failed `POST /api/applications/:id/update` answers with its `steps` |
| `config-patch` | `GET /api/applications/:id/config` has `fields` and `applied`; `PATCH` changes and applies variables |
| `domain-change` | `PUT /api/applications/:id/domain` |

---

### 📡 Live Data

#### `GET /api/stream?topics=apps,app:12`
One stream of server-sent events for everything that changes by itself. Each event is `{"topic": "...", "data": ...}`. The latest value of every topic is sent at first, and again whenever it changes.

| Topic | Data |
|---|---|
| `apps` | Status and containers of all applications |
| `app:<id>` | One application, with the CPU and memory use of its running containers: `cpu_percent` (100 is one core), `memory` and `memory_limit` in bytes. It is sent on every change, and every 3 seconds while containers run (the first CPU value after 1 second). An app that does not exist sends nothing |
| `backups`, `backups:<app id>` | All backups, or those of one application, with their progress |
| `server` | CPU, memory and disk use of the server (full panel only) |

A topic is collected once for all viewers, and only while someone watches it. To add one, register a source with `live.Register` (`internal/shared/live`) and read it in the UI with `useLive(topic, callback)`. The UI opens one connection per browser tab for all its topics.

---

### 🌐 Caddy and Site Configurations

Caddy is the only web server. It runs as the Docker container `deployberry-caddy` (image `caddy:2.10`, `restart: unless-stopped`) on the host's network, so it binds 80 and 443 itself and reaches apps on `127.0.0.1:<host port>`. Its configuration stays on the host: `/etc/caddy/Caddyfile` imports `/etc/caddy/sites/*`, and both are mounted read-only. Certificates and Caddy's state are in `/var/lib/deployberry/caddy` (`data`, `config`), so they survive a new container. Sites are loaded with `docker exec deployberry-caddy caddy reload`. The code is in `internal/shared/webservers/container.go`.

- `deployberry install-caddy` (and `install.sh --install-caddy`) installs Docker if needed and starts the container.
- When the panel starts on a server that still uses the Caddy system package, it moves to the container: it stops and disables `caddy.service`, copies the package's certificates from `/var/lib/caddy/.local/share/caddy`, starts the container and publishes the saved sites. The package stays installed but disabled.
- Caddy is never started while another program listens on 80 or 443, and nothing is stopped for it.
- Servers without Docker keep using the system package (`mode: "system"`).

#### `POST /api/caddy/install`, `/start`, `/stop`, `/restart`, `/reload`, `/uninstall`
Installs or controls Caddy. The response lists each step with its output (`steps`). `install` and `start` publish every saved site. `install`, `start` and `restart` answer `409` when another program holds port 80 or 443, with the reason in `error` (`"Port 80 is used by nginx (pid 812). Stop it to let Caddy start."`). `uninstall` removes the container and keeps the certificates.

#### `GET /api/caddy/status`
```json
{ "success": true, "installed": true, "active": false, "version": "2.10.2", "mode": "docker",
  "error": "Port 80 is used by nginx (pid 812). Stop it to let Caddy start.", "output": "..." }
```
- `installed`: the container exists; `active`: it runs. `version` is known while it runs.
- `error` says why Caddy does not run, and is left out while it does. `output` holds the container's latest log lines.

#### `GET /api/webconfigs`
Lists all site configs stored in the database.
- **Response**:
  ```json
  {
    "success": true,
    "configs": [
      {
        "domain": "example.com",
        "root_path": "/var/www/html/example.com",
        "reverse_proxy_url": "http://127.0.0.1:9000",
        "enable_gzip": true,
        "enable_cache": true,
        "webserver": "caddy",
        "ssl": false,
        "created_at": "2026-07-03T16:31:41Z",
        "updated_at": "2026-07-03T16:31:41Z"
      }
    ]
  }
  ```

#### `POST /api/webconfigs`
Creates a Caddy site, saves it to the database and publishes it through Caddy (`/etc/caddy/sites/`). When Caddy is not installed or not running, the site is only saved and the response has a `warning`; installing or starting Caddy publishes all saved sites. The domain must be a valid host name; the path and proxy URL may not contain spaces, braces or `#`.
- **Request Body**:
  ```json
  {
    "domain": "example.com",
    "root_path": "/var/www/html",
    "reverse_proxy_url": "http://127.0.0.1:9000",
    "enable_gzip": true,
    "enable_cache": false
  }
  ```

#### `POST /api/webconfigs/:domain/deploy` and `/recreate`
Writes a stored configuration to Caddy again and reloads it.

#### `DELETE /api/webconfigs/:domain`
Removes the site from Caddy and from the database.

---

### 📦 Applications Manager (Unified Lifecycle)

These endpoints manage installed container apps. Records of native apps left from an older installation are listed, but every action on them except deleting the record returns an error: they are managed by the `legacy/native` release.

#### `GET /api/applications`
Queries all installed applications.
- **Query Parameters**: `?search=`, `?status=`, `?provider=`
- **Response**:
  ```json
  {
    "success": true,
    "data": [
      {
        "id": 1,
        "path": "/opt/apps/my-app",
        "domain": "my-app.localhost",
        "provider": "custom",
        "title": "my-app",
        "display_name": "My App",
        "version": "1.0",
        "runtime": "docker",
        "status": "running"
      }
    ]
  }
  ```

#### `GET /api/applications/:id`
Retrieves application details, configuration properties, and its manifest-defined commands (top-level `commands`, left out when there are none).
- `public_port` is true when the app's port is published on every interface (see "Ports of apps with a domain").

#### Ports of apps with a domain
Ports that Docker publishes bypass the server's firewall. An app with a domain is reached through Caddy, so its `HOST_PORT` listens on `127.0.0.1` only; an app without a domain publishes it on every interface. Templates keep publishing `"{HOST_PORT}:<port>"`: the panel adds or removes the address whenever it writes the compose file (install, update, applied settings, domain change). Addresses that a template sets itself stay, except `0.0.0.0`. Apps installed earlier switch at their next update.

#### `GET /api/applications/:id/config`
The variables of a container app.
```json
{ "success": true, "data": {
  "variables": { "WORDPRESS_DB_PASSWORD": "k3j...", "WP_DEBUG": "false" },
  "fields": [ { "key": "WORDPRESS_DB_PASSWORD", "prompt": "Database password", "default": "", "required": true,
                "secret": true, "generate": true, "type": "text", "options": [], "helper": "" } ],
  "applied": true } }
```
- `variables` are what the next update or apply writes to `.env`, without the panel's own keys. Values are plaintext.
- `fields` are the variables of the app's template, with every key present; none for custom apps.
- `applied` is false when the running `.env` differs from `variables`, for example after a change that was stored only.

#### `PATCH /api/applications/:id/config`
Changes some variables of a container app and, with `apply`, applies them.
```json
{ "set": { "WP_DEBUG": "true" }, "unset": ["OLD_KEY"], "apply": true, "force": false }
```
- Keys in `set` are added or replaced, keys in `unset` removed, the others kept. The answer has the new `data` as in `GET`.
- `400` for the panel's own keys (`APP_PATH, APP_NAME, DOMAIN, HOST_PORT, APP_PORT, DEPLOYMENT_METHOD, GIT_REPO, GIT_BRANCH, COMPOSE_PROJECT_NAME`), invalid names, values with a line break, and for removing or emptying a generated variable. Changing a generated variable needs `"force": true`: a database keeps the password it was created with.
- `409` while the app is being installed, or while another operation runs on it.
- Applying rewrites `.env` and `docker-compose.yml` from the template stored with the app at its install or last update, and runs `docker compose up -d`, which recreates only what changed. It fetches no template or image and runs no update steps. The answer adds `steps` and `status`. Apps installed before templates were stored answer `409` (`"Redeploy this app once before applying settings"`) until their next update. When applying fails, the variables stay stored and the answer is `500` with `"Saved, but applying failed: ..."` and `steps`.

#### `PUT /api/applications/:id/domain`
Gives a container app another domain, or none with `""`: `{ "domain": "shop.example.com" }`.
- The new site is published first, then the settings are applied (as above) with the new `DOMAIN`, and the old site is removed last. When something fails, the app keeps its old domain and site, and the answer is `500` with `steps`.
- **Response**: `{ "success": true, "domain": "shop.example.com", "steps": [...], "status": "running" }`, with a `warning` when Caddy is not running: the site is then published when it starts.
- `400` for an invalid domain, `409` when another app or site uses it, or for apps without a stored template. An unchanged domain answers `200` without doing anything. The app's folder keeps its name.

#### `GET /api/applications/:id/status`
Returns the application's status. For container apps it is read from Docker, with the state, health, exit code and restarts of each container in `containers`, and `started_at` of the main one.

The panel follows Docker's events and stores each container app's status, so `GET /api/applications` and its `?status=` filter are current too:

| Status | Meaning |
|---|---|
| `running` | All containers run, and their health checks pass |
| `starting` | Running, but a health check has not passed yet |
| `degraded` | A part of the app is down or unhealthy |
| `restarting` | The app crashes and Docker restarts it again and again |
| `crashed` | The app was stopped by an error or ran out of memory |
| `stopped` | The app was stopped, or has no containers |
| `unknown` | Docker is not reachable |
| `installing`, `failed` | The installation is running or has failed |

#### `POST /api/applications/:id/start`
Starts the application's compose stack. This and the next two return the resulting `status`.

#### `POST /api/applications/:id/stop`
Stops the application.

#### `POST /api/applications/:id/restart`
Restarts the application.

#### `POST /api/applications/:id/update`
Pulls the Git repository (with the `git` deployment method), fetches the latest template, rewrites the compose stack and runs the template's update steps. Volumes and the app's settings are kept, and the template is stored with the app. A failed update answers with the `steps` that ran.

#### `POST /api/applications/:id/republish-webconfig`
Publishes the app's domain through Caddy again. Returns `409 Conflict` when Caddy is not installed or not running.

#### `POST /api/applications/:id/command`
Runs a command defined in the app's template inside its container.
- **Request Body**:
  ```json
  {
    "command": "build_assets",
    "args": {
      "ENV": "production"
    }
  }
  ```

#### `GET /api/applications/:id/logs`
Fetches the compose stack's logs: `{"success": true, "logs": "..."}`.
- **Query Parameters**: `?lines=100` (all lines without it), `?service=web` for the logs of one compose service. A service that is not in the app's `docker-compose.yml` answers `400`.

#### `GET /api/applications/:id/logs/stream`
Follows a container app's logs as server-sent events (`docker compose logs -f --no-color`), starting with the last lines.
- **Query Parameters**: `?tail=200` (lines to start with: 0 to 5000, 200 by default), `?service=web` for one compose service.
- **Events**: one per line of output, without its newline; `: keep-alive` comments every 25 seconds in between. When `docker compose logs` exits by itself, because the app's containers stopped or were removed, one `end` event follows and the stream closes:
  ```
  data: {"line":"web-1  | 10.0.0.1 - GET / 200"}
  data: {"end":true,"reason":"The app's containers stopped"}
  ```
  When the process fails, `reason` says why.
- The `docker compose logs` process, and everything it started, is killed as soon as the client disconnects.
- **Errors**: `400` for a bad `tail` or an app that is not a container app, `404` for an unknown app or service, `429` (`"Too many log streams for this app"`) when the app already has 3 open streams.

#### `GET /api/applications/:id/files`
Lists editable files. Container apps have none: their compose file and `.env` are rewritten on every update.

#### `DELETE /api/applications/:id`
Stops and removes the compose stack. Without `?keep_data=true` it also removes the app's volumes, files and Caddy site.

---

### 💾 Backups

Backups are [restic](https://restic.net) snapshots. The panel downloads a fixed restic release on first use and checks its checksum. Only changed data is stored, encrypted with the recovery key. They are kept on the server (`/var/lib/deployberry/backups/restic`), on S3-compatible storage, or on both. With both, each backup is complete once it is stored on the server, and is then copied to S3.

A backup contains:
- The app's folder: compose file, `.env` and source code.
- MySQL, MariaDB and PostgreSQL databases, exported as SQL while they run, with all databases, users and permissions. MariaDB roles are not included. If only the app's own database user is known (random root password), only what that user can see is exported.
- All other volumes of the app, as files. This includes the files of databases that are stopped.

Not included are folders outside of the app's folder, volumes shared with other apps, and volumes on network storage. Each backup lists these as warnings.

Compose files can control this with labels on a service:

| Label | Effect |
|---|---|
| `deployberry.backup.database` | `mariadb`, `mysql` or `postgres` exports the service's database; `none` copies its files. Without it, the official images are recognized. |
| `deployberry.backup.exclude` | Folders inside the container that are left out, separated by commas |
| `deployberry.backup.stop` | `"true"` stops the service while its files are copied |

A restore replaces the app's folder, volumes and databases. The previous data is only renamed until the restored app has started. If a step fails, or the panel is stopped in between, it is put back.

An app can do one thing at a time: while it is backed up, restored or updated, other operations on it return `409 Conflict`.

#### `POST /api/applications/:id/backups`
Starts a backup and returns its `id` (`202 Accepted`). With `{"stop_app": true}`, all services except exported databases are stopped during the backup.

#### `GET /api/applications/:id/backup-schedule`, `PUT /api/applications/:id/backup-schedule`
When the app is backed up, and how many of these backups are kept on the server (`keep_local`) and on S3 (`keep_remote`).
```json
{
  "enabled": true,
  "cron": "0 3 * * *",
  "stop_app": false,
  "keep_local": { "last": 7, "daily": 0, "weekly": 0, "monthly": 0 },
  "keep_remote": { "last": 7, "daily": 30, "weekly": 0, "monthly": 6 }
}
```
- `cron` has five fields in the server's time zone. Backups must be at least 15 minutes apart.
- A backup that was missed while the server was off is made once, after it starts.
- `last` keeps the newest backups; `daily`, `weekly` and `monthly` keep the newest one of as many days, weeks and months. A backup is deleted when no rule keeps it.
- Old backups are deleted only after a successful scheduled backup. One that S3 should keep stays on the server until it was copied. Backups made by hand or before a restore are never deleted automatically.
- Copies to S3 that failed are tried again every hour.

#### `GET /api/backups/schedules`
Lists all container apps with their active schedule, or `null`.

#### `GET /api/backups`
Lists backups, with `?app_id=` those of one application. `status`, `remote_status` (copy to S3) and `restore_status` are `queued`, `running`, `completed` or `failed`. Backups stay when their application is deleted.

#### `POST /api/backups/:id/restore`
Restores the application. Its current state is backed up first, unless the request has `{"safety_backup": false}`.

#### `POST /api/backups/:id/upload`
Copies a backup to S3 that is stored only on the server.

#### `POST /api/backups/:id/download`
Returns a `url` that downloads the backup as `.tar.gz`, once and within a minute.

#### `DELETE /api/backups/:id`
Deletes a backup from the server and from S3.

#### `GET /api/backups/settings`, `PUT /api/backups/settings`
Where backups are stored. New settings are tried before they are saved. The secret key is never returned; leave it out to keep it.
```json
{
  "local": true,
  "s3": {
    "enabled": true,
    "endpoint": "https://s3.example.com",
    "region": "us-east-1",
    "bucket": "my-backups",
    "folder": "deployberry/server-1",
    "access_key": "...",
    "secret_key": "..."
  }
}
```

#### `GET /api/backups/recovery-key`
Returns the key that encrypts all backups. Keep a copy outside of the server.

#### Recovering after the server was lost
The panel cannot import backups from S3 yet. Any restic program opens them with the recovery key:
```bash
export RESTIC_PASSWORD="recovery key" AWS_ACCESS_KEY_ID="..." AWS_SECRET_ACCESS_KEY="..."
restic -r s3:https://s3.example.com/my-backups/deployberry/server-1 snapshots
restic -r s3:https://s3.example.com/my-backups/deployberry/server-1 restore SNAPSHOT_ID --target ./restored
```
The restored files include `backup.json`, which describes the app and its volumes, and the database exports.

---

### 🐳 Container Apps Registry

Manages templates and installations of Docker Compose apps.

#### `GET /api/containerapps/registry`
Lists container app templates in the registry.

#### `GET /api/containerapps/registry/:slug/requirements`
Returns the template's variables and checks whether Docker and its Compose plugin are installed.

#### `POST /api/containerapps/registry/:slug/install`
Deploys compose template or docker image, binds host ports, and deploys reverse proxy configs.
- **Request Body**:
  ```json
  {
    "appName": "my-nginx",
    "domain": "nginx.localhost",
    "path": "/opt/apps",
    "deploymentMethod": "none",
    "image": "docker.io/library/nginx:alpine",
    "container_port": 80,
    "volumes": ["/usr/share/nginx/html"]
  }
  ```
- `volumes` (optional) lists folders inside a single-container app (image or Dockerfile) whose data is kept in named volumes. Folders that the image declares itself are added automatically. Compose files define their own volumes.
- `path` is the parent folder: the app is installed in `path/domain`, or `path/appName` without a domain.
- **Response**:
  ```json
  {
    "success": true,
    "message": "Installed successfully",
    "steps": [ { "index": 0, "name": "...", "output": "...", "error": "" } ],
    "app": { "id": 12, "path": "/opt/apps/nginx.localhost", "domain": "nginx.localhost",
             "host_port": 9001, "project_name": "my-nginx-a1b2c3", "status": "running" }
  }
  ```
- `409` when another app uses the domain (`"blog.example.com is already used by the app blog"`, or `"... by a web site"`) or the folder (`"Another app already uses /var/www/blog"`). This is checked before anything is created. Domains are stored in lower case.
- `app` is the app that was created, so that an orchestrator can use its `id` without searching. An installation that fails after the app's record was created sends `app` in the error body too, with `status` `failed`, so the app can be deleted or installed again.
- The response has a `warning` when the app runs but its domain could not be published, for example because Caddy is not installed. App updates report this the same way.

---

## 📜 Container App Templates & System Variables

Container app templates are YAML files in the `containerapps` folder of [deployberry-manifests](https://github.com/riyaz7us/deployberry-manifests). Each holds a compose template, the variables to ask for, and optional install, update and custom commands.

The reference for the template format and its keys is:
- [container.schema.yaml](https://github.com/riyaz7us/deployberry-manifests/blob/master/container.schema.yaml)

### System Variables Reference

DeployBerry sets these variables, which templates use as `{VARIABLE_NAME}` in the compose template and in commands. Users cannot override them:

| Variable | Description |
|---|---|
| `{APP_PATH}` | Absolute path of the app's folder, which holds `docker-compose.yml` and `.env`. |
| `{APP_NAME}` | Name of the application. |
| `{DOMAIN}` | Domain configured for the application, if any. |
| `{HOST_PORT}` / `{APP_PORT}` | Host port bound to the app's container; Caddy proxies the domain to it. |
| `{DEPLOYMENT_METHOD}` | Source deployment method chosen at install. |
| `{GIT_REPO}` | Source Git URL (with the `git` deployment method). |
| `{GIT_BRANCH}` | Git branch to check out (with the `git` deployment method). |
| `{COMPOSE_PROJECT_NAME}` | Unique Compose project of the app, which prefixes its volumes. Apps installed by older releases have none and use their folder's name. |

### Brief Instruction for Writing Templates

1. **Use matching file names**: Place the template in `containerapps/` named `<slug>.manifest.yaml`, where `<slug>` matches its `name` field.
2. **Register the template**: Append an entry with the same `slug` to `containerapps/index.json`.
3. **Publish one port**: Map the app's web port to `{HOST_PORT}` in the compose template, so Caddy can proxy the domain to it.
4. **Name the main service `app`**: Commands run in it unless they set a `service`.
5. **Keep data in named volumes**: The app's folder holds only the compose file, `.env` and source code.
6. **Generate secrets**: Set `generate: true` on passwords instead of giving them a default, so that every installation gets its own.

---

## 🤖 Orchestrator Mode (Agent Auto-Registration)

For cloud providers and managed hosting platforms, DeployBerry supports an automated **Orchestrator Mode**. In this mode, DeployBerry provisions itself on first boot / `cloud-init`, generates a long-lived JWT Bearer token, and registers itself with your centralized orchestrator webhook callback.

### 🚀 Provisioning via `cloud-init` or First Boot Script

Include the installation command in your `cloud-init` / user-data provisioning script. Supply your single-use registration key and hook endpoint as environment variables:

```yaml
#cloud-config
runcmd:
  - export DEPLOYBERRY_HOOK_ENDPOINT="https://orchestrator.provider.com/v1/agent/register"
  - export DEPLOYBERRY_TEMP_KEY="dbe_tmp_98127391823"
  - export DEPLOYBERRY_WHITELIST_IP="192.168.1.50"
  - curl -fsSL https://raw.githubusercontent.com/riyaz7us/deployberry/master/install.sh | sudo -E bash
```

Alternatively, run the agent registration CLI command on first boot after installation:

```bash
sudo deployberry register-agent \
  --hook-endpoint="https://orchestrator.provider.com/v1/agent/register" \
  --temp-key="dbe_tmp_98127391823" \
  --whitelist-ip="192.168.1.50"
```

---

### 🔄 Registration Flow Sequence

```
┌────────────────────────┐                    ┌────────────────────────────────┐
│  Orchestrator Platform │                    │ VPS (DeployBerry Agent)        │
└───────────┬────────────┘                    └───────────────┬────────────────┘
            │ 1. Generates single-use                 │
            │    temporary key (TTL ~15 min)          │ (Runs install.sh via
            │────────────────────────────────────────>│  cloud-init / first-boot)
            │                                         │
            │                                         │ 2. Initializes database &
            │                                         │    generates long-lived JWT
            │ 3. Verifies temp key, stores            │    signed with master JWT_SECRET
            │    permanent JWT in DB                  │
            │<────────────────────────────────────────│
            │   POST /hook_endpoint                   │
            │   { temp_key, agent_token, hostname }   │
            │                                         │
            │ 4. Calls DeployBerry APIs using         │
            │    Authorization: Bearer <agent_token>  │
            │────────────────────────────────────────>│ 5. Validates via standard
                                                      │    authMiddleware handler
```

---

### 📦 Webhook POST Payload

When `deployberry register-agent` executes, DeployBerry sends a `POST` request to `DEPLOYBERRY_HOOK_ENDPOINT` with `Content-Type: application/json`:

```json
{
  "temp_key": "dbe_tmp_98127391823",
  "agent_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "hostname": "vps-nyc-01",
  "whitelist_ip": "192.168.1.50"
}
```

- `temp_key`: Single-use temporary registration token generated by the orchestrator prior to VPS launch.
- `agent_token`: Long-lived JWT token (10-year expiration) generated by DeployBerry for `username: "orchestrator"`.
- `hostname`: System hostname reported by `os.Hostname()`.
- `whitelist_ip`: Optional IP address allowed to use `agent_token` (see below).

---

### 🔐 Authenticating Requests as an Orchestrator

Once registered, the Orchestrator executes control actions (creating apps, querying metrics, managing files) by passing the stored `agent_token` in standard HTTP headers:

```http
GET /api/applications HTTP/1.1
Host: <vps-ip>:7717
Authorization: Bearer <agent_token>
```
DeployBerry’s existing `authMiddleware` verifies the JWT signature and authorizes the request instantly without needing password re-authentication.

### 🛡️ IP Whitelist

When `register-agent` was given `--whitelist-ip`, the agent token (the JWT with `"role": "agent"`) is accepted only from that address; requests from any other address get `403` with the usual error body. Several addresses can be given, separated by commas. The whitelist limits only the agent token:
- tokens from `POST /api/login`, the login itself and public routes such as `/api/backup-downloads/:token` are not limited, so the panel's own users can still sign in from anywhere;
- the client's address is the connection's peer. `X-Forwarded-For` is believed only when the peer is this server itself (`127.0.0.1` or `::1`, a local reverse proxy), and then only its last address, the one that proxy added. A local request without that header counts as `127.0.0.1`.


