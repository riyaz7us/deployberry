.PHONY: build ui backend agent test dev-setup dev-check run run-agent run-ui clean

# The version that GET /api/version reports: `make agent VERSION=1.4.0`, or the git tag by default
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GO_BUILD = CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X github.com/riyaz7us/deployberry/internal/shared/version.Version=$(VERSION)" -buildvcs=false

# The panel manages system services, so it has to run as root. For other users, `go run` compiles
# as that user and starts only the result with sudo.
GO_RUN = ENV=dev go run $(shell [ "$$(id -u)" = 0 ] || echo "-exec 'sudo --preserve-env=ENV,PORT,JWT_SECRET'")

build: ui backend agent

ui:
	cd ui && pnpm build && pnpm generate

# The full panel: container apps, panel features and the web UI (build the UI first)
backend:
	$(GO_BUILD) -o bin/deployberry-linux-amd64 ./cmd/deployberry

# The API for orchestrators: the same API as the panel, no UI
agent:
	$(GO_BUILD) -o bin/deployberry-agent-linux-amd64 ./cmd/deployberry-agent

test:
	GOOS=linux go vet ./...
	go test ./internal/...

# Prepares this machine for development (once): app user, environment file, app templates
dev-setup:
	bash scripts/dev-setup.sh

dev-check:
	@id -u panel_apps >/dev/null 2>&1 || { echo "The app user 'panel_apps' is missing. Run 'make dev-setup' first."; exit 1; }

run: dev-check
	$(GO_RUN) ./cmd/deployberry

run-agent: dev-check
	$(GO_RUN) ./cmd/deployberry-agent

run-ui:
	cd ui && pnpm dev

clean:
	rm -rf bin/ releases/ ui/dist
	mkdir -p ui/dist
	echo "Placeholder" > ui/dist/placeholder.txt
