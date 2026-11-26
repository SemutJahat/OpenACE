.PHONY: build dev test app app-dev app-windows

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

# Windows desktop app (MyGo): NSIS installers for amd64 and arm64 in build/.
# The console openace.exe goes in bin\ beside OpenACE.exe (agents call it).
app-windows:
	cd web && npm ci && npm run build
	@git checkout web/dist/.gitkeep 2>/dev/null || touch web/dist/.gitkeep
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o cmd/openace-app/resources/windows-amd64/bin/openace.exe ./cmd/openace
	GOOS=windows GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o cmd/openace-app/resources/windows-arm64/bin/openace.exe ./cmd/openace
	@# makensis 3.13 crashes (std::bad_alloc) without a locale, e.g. in agent shells.
	LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 go tool mygo build -platform windows/amd64,windows/arm64 -o ../../build ./cmd/openace-app
