# legacy/native branch

This branch is master plus native app support. Native support is an add-on, so master's
changes merge into it with few or no conflicts. Keep it that way: put native code in the
add-on folders and keep edits to master's files to the short list below.

## What the add-on consists of

**Only on this branch (master never touches these):**

- `internal/native/`: languages, databases, SQL operations, oxmgr processes, the native installer
  (`appinstaller`), cron, the YAML system manifests and their runner, and `models` (the native
  database tables, migrated by `native.Init`).
- `internal/native/apps.go`: manages native apps through master's `/applications` API by setting
  `containerapps.OtherApps`.
- `ui/layers/native/`: the native pages and components. Nuxt loads `ui/layers/*` automatically;
  the layer's `app.config.ts` adds the sidebar and dashboard links.
- This file.

**Small edits to master's files** (these are where a merge can conflict):

| File | Change |
|---|---|
| `cmd/deployberry/main.go` | `native.Init()` and `native.RegisterRoutes(api)` |
| `internal/shared/webservers/webservers.go`, `caddy.go` | `PHPVersion` field, saved and served with `php_fastcgi` |
| `internal/shared/repository/sqlite.go` | `PHPVersion` column of `WebConfig` |
| `internal/cli/cli.go`, `scripts/dev-setup.sh` | Composer and uv paths in `/etc/deployberry/env.sh` |
| `go.mod`, `go.sum` | MySQL, Postgres, semver and cron libraries |
| `README.md` | The note at the top |

Nginx is not managed on this branch either: sites are served by Caddy, which runs PHP apps
through `php_fastcgi`. The last release with Nginx is the `v1-native-final` tag.

## Taking changes from master

```bash
git checkout legacy/native
git merge master
GOOS=linux go build ./... && go test ./internal/...
(cd ui && pnpm generate)
```

Resolve conflicts in favour of master, then reapply the edit from the table above. If master
changes an interface the add-on uses (such as `containerapps.AppProvider` or
`webservers.WebConfig`), update `internal/native` to match.

Never cherry-pick native removals or rename native code back into master's folders.
