.PHONY: build dev test app app-dev

build:
	cd web && npm ci && npm run build
	@touch web/dist/.gitkeep  # vite empties dist/; keep the embed placeholder
	go build -o openace ./cmd/openace

# Runs the server (from source) and the Vite dev server; Ctrl-C stops both.
dev:
	@trap 'kill 0' INT TERM EXIT; \
	go run ./cmd/openace serve & \
	(cd web && npm run dev) & \
	wait

test:
	go test ./...
	cd web && npm test -- --run

# macOS desktop app (MyGo): OpenACE.app and a .dmg in build/.
app:
	cd web && npm ci && npm run build
	@git checkout web/dist/.gitkeep 2>/dev/null || touch web/dist/.gitkeep
	go tool mygo build -platform darwin/universal -o ../../build ./cmd/openace-app

app-dev:
	go tool mygo dev ./cmd/openace-app
