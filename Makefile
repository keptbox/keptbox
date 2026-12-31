.PHONY: dev-server dev-web test test-server test-web build build-arm64 web image audit desktop desktop-packages

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# The public keys releases are signed with, if not the built-in one: see docs/adr/0024-kept-update.md.
UPDATE_KEYS ?=
LDFLAGS := -s -w -X github.com/keptbox/keptbox/server/internal/version.Version=$(VERSION) \
	$(if $(UPDATE_KEYS),-X github.com/keptbox/keptbox/server/internal/update.PublicKeys=$(UPDATE_KEYS))

dev-server:
	cd server && go run ./cmd/kept serve --data-dir ../data --log-level debug

dev-web:
	cd web && pnpm dev

test: test-server test-web

test-server:
	cd server && go vet ./... && go test -race -timeout 60m ./...

test-web:
	cd web && pnpm check

web:
	cd web && pnpm install --frozen-lockfile && pnpm build

build: web
	cd server && CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/kept ./cmd/kept

# The same for a Raspberry Pi and other 64-bit ARM machines, with the web app `make build` left.
build-arm64:
	@test -f server/internal/web/dist/index.html || { echo "run make build first: the web app goes inside"; exit 1; }
	cd server && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/kept-arm64 ./cmd/kept

# The desktop client (ADR 0033, ADR 0045): CGO and OpenGL, built on the system it is for.
desktop:
	cd server && CGO_ENABLED=1 go build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/keptbox-desktop ./cmd/keptbox-desktop

# As an AppImage, a .deb, an .rpm and Arch's package, for every Linux still looked after (ADR 0083): only podman is needed.
desktop-packages:
	UPDATE_KEYS="$(UPDATE_KEYS)" tools/desktop-packages.sh "$(VERSION)" bin/desktop

image:
	docker build -f deploy/Dockerfile --build-arg VERSION=$(VERSION) -t keptbox:$(VERSION) .

# Known flaws in dependencies. Run before every release.
audit:
	cd server && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
	cd web && pnpm audit --prod
	cd site && pnpm audit
	# The app's packages too, which the others do not know. The list is fetched, and nothing of ours is sent.
	cd server && go run github.com/google/osv-scanner/v2/cmd/osv-scanner@v2.8.1 scan source --offline-vulnerabilities --download-offline-databases \
		--config ../osv-scanner.toml -L go.mod -L ../web/pnpm-lock.yaml -L ../site/pnpm-lock.yaml -L ../mobile/pubspec.lock
	tools/rclone-version.sh

