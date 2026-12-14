.PHONY: build ui backend containerapps dev-setup dev-check run run-containerapps run-ui clean

# The panel manages system services, so it has to run as root. For other users, `go run` compiles
# as that user and starts only the result with sudo.
GO_RUN = ENV=dev go run $(shell [ "$$(id -u)" = 0 ] || echo "-exec 'sudo --preserve-env=ENV,PORT,JWT_SECRET'")

build: ui backend containerapps

ui:
	cd ui && pnpm build && pnpm generate

backend:
	cd deployberry && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -buildvcs=false -o ../bin/deployberry-linux-amd64 .

containerapps:
	cd deployberry && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags containerapps_only -trimpath -ldflags="-s -w" -buildvcs=false -o ../bin/containerapps-linux-amd64 .

# Prepares this machine for development (once): app user, environment file, app templates
dev-setup:
	bash scripts/dev-setup.sh

dev-check:
	@id -u panel_apps >/dev/null 2>&1 || { echo "The app user 'panel_apps' is missing. Run 'make dev-setup' first."; exit 1; }

run: dev-check
	cd deployberry && $(GO_RUN) .

run-containerapps: dev-check
	cd deployberry && $(GO_RUN) -tags containerapps_only .

run-ui:
	cd ui && pnpm dev

clean:
	rm -rf bin/ releases/ ui/dist
	mkdir -p ui/dist
	echo "Placeholder" > ui/dist/placeholder.txt
