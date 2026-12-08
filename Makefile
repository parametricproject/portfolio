export GOMODCACHE := $(CURDIR)/build/gomodcache
export GOCACHE := $(CURDIR)/build/gocache
export TMPDIR := $(CURDIR)/build/tmp
# Keep compiler-generated packages outside Go wildcard discovery.
export GOTMPDIR := $(TMPDIR)/.go-work
export npm_config_cache := $(CURDIR)/build/npm-cache
export npm_config_offline := true
export GOTOOLCHAIN := local
export GOPROXY := off
export GOTELEMETRY := off
export GOENV := off
export GOFLAGS := -buildvcs=false
export CGO_ENABLED := 0

.PHONY: build gui test check poc clean
build: gui
	@mkdir -p build/pi-rev-01-r2
	@test ! -L build/pi-rev-01-r2/portfolio-primary
	go build -mod=readonly -buildvcs=false -trimpath -o build/pi-rev-01-r2/portfolio-primary ./cmd/portfolio

gui:
	@test ! -L frontend/dist
	@mkdir -p "$(GOTMPDIR)"
	@test -d build/frontend-deps/node_modules || { echo 'Stage frontend dependencies as described in README.md'; exit 1; }
	@test -e frontend/node_modules || ln -s ../build/frontend-deps/node_modules frontend/node_modules
	cd frontend && npm run build

check: gui
	cd frontend && npm test
	go test -mod=readonly ./internal/core ./internal/localhttp ./frontend

test: check
	go test -mod=readonly ./cmd/... ./internal/... ./frontend

# Keep this launch scoped to the development installation, even if the shell
# already exports a different XDG data home.
poc: build
	@test ! -L "$(CURDIR)/build/primary-development-data"
	@mkdir -p -m 700 "$(CURDIR)/build/primary-development-data"
	XDG_DATA_HOME="$(CURDIR)/build/primary-development-data" ./build/pi-rev-01-r2/portfolio-primary

# The POC installation lives under build/. Remove only named build products.
clean:
	rm -f -- build/pi-rev-01-r2/portfolio-primary
	rm -rf -- frontend/dist

# Include every package under the repository. An accidental development probe
# outside the disposable nested modules will surface during this check.
.PHONY: verify
verify: test build
	CGO_ENABLED=1 go test -mod=readonly -count=1 -race ./...
	go vet -mod=readonly ./...
	go mod verify

.PHONY: primary-image
primary-image: build
	python3 packaging/image.py

.PHONY: primary-package-check
primary-package-check: primary-image
	python3 packaging/verify.py
verify: primary-package-check

.PHONY: verify-embedded-build
verify-embedded-build: build
	@set -eu; candidate=$$(mktemp "$(TMPDIR)/portfolio-rebuild.XXXXXXXX"); trap 'rm -f -- "$$candidate"' EXIT; \
	  go build -mod=readonly -buildvcs=false -trimpath -o "$$candidate" ./cmd/portfolio; \
	  cmp build/pi-rev-01-r2/portfolio-primary "$$candidate"
verify: verify-embedded-build
