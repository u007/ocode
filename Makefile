.PHONY: signing-cert restart-app test-judges test-postgres build build-all build-darwin build-linux build-windows clean install release test web-build web-dev dev production close kill-ports models-snapshot docker-build docker docker-serve docker-run desktop install-desktop desktop-app desktop-icon-windows docker-desktop-darwin docker-desktop-linux docker-desktop-linux-arm docker-desktop-windows build-desktop-all docker-release prepare-htr-assets htrcli-bundle up-patch up-minor version-up
-include .env

APP      := ocode
VERSION  := $(shell grep "Version" internal/version/version.go | cut -d'"' -f2)
LDFLAGS  := -ldflags="-s -w"
OUTDIR   := release
DESKTOP_REMOTE_DIR := bin/remote-binaries/$(VERSION)

.PHONY: desktop-remote-binaries velo-remote-binaries

# HTR is bundled only into managed-Chrome builds. Source checkouts are kept
# outside this repository so ordinary contributors can build ocode with HTR
# disabled/fallback behavior; install/desktop builds fail with an actionable
# message when the approved sibling assets are unavailable.
HTRCLI_ROOT       ?= ../how-to-recorder/htrcli
# Velo is optional. It is provisioned to remote hosts beside ocode, so its
# sources are a sibling checkout the same way. A missing checkout is a warning
# and a skip; a present checkout that fails to build still fails the build.
VELO_ROOT         ?= ../velo
HTR_EXTENSION_DIR ?= ../how-to-recorder/build
HTR_GOOS          ?= $(shell go env GOOS)
HTR_GOARCH        ?= $(shell go env GOARCH)
HTRCLI_BIN        ?=
# Stamped into htrcli's --version (commands.Version) so the remote can report it.
HTRCLI_VERSION    ?= $(shell git -C "$(HTRCLI_ROOT)" describe --tags --always --dirty 2>/dev/null || echo dev)
HTRCLI_LDFLAGS    := -ldflags "-s -w -X github.com/u007/htrcli/internal/commands.Version=$(HTRCLI_VERSION)"
HTR_BUNDLE        := internal/browse/cdp/htr-assets.zip

# The HTR bundle is produced from out-of-tree sources and is never committed,
# so it is embedded only when the `htr` build tag is set. Targets that depend on
# prepare-htr-assets therefore pass HTRTAGS; every other target builds without
# the tag and reports the optional bundle as unavailable at runtime.
HTRTAGS := -tags htr

# Same pattern for the models.dev snapshot: a regenerable ~3 MB build input that
# is not committed. `models-snapshot` generates it, MODELS_TAGS embeds it, and the
# targets below pass both so a shipped binary keeps offline model metadata. A
# build without the tag has no embedded snapshot and resolves the registry from
# the runtime cache plus a live models.dev fetch, which is the same path a stale
# snapshot already took.
MODELS_TAGS := -tags models
RELEASE_TAG_NAMES := htr models
RELEASE_TAGS := -tags "$(RELEASE_TAG_NAMES)"

# ── Default: build for current platform ──────────────────────────────────────

build: web-build
	go build $(LDFLAGS) -o $(APP) .

# ── Install ──────────────────────────────────────────────────────────────────

install: web-build prepare-htr-assets models-snapshot
	go build $(RELEASE_TAGS) $(LDFLAGS) -o bin/$(APP) .
	go install $(RELEASE_TAGS) $(LDFLAGS) .

# ── Version bumps ────────────────────────────────────────────────────────────
# Update the canonical Go version and [Unreleased] changelog entry, then install
# the CLI and package the macOS app with that version. The recursive makes are
# deliberately sequential: prerequisites do not guarantee ordering under -j.

up-patch:
	./scripts/bump-version.sh patch
	$(MAKE) install
	$(MAKE) desktop-app

up-minor:
	./scripts/bump-version.sh minor
	$(MAKE) install
	$(MAKE) desktop-app

# Bump only: update internal/version/version.go and the [Unreleased] changelog
# entry. Use this when the binaries are rebuilt separately.
version-up:
	./scripts/bump-version.sh patch

# ── Desktop (Wails v3 shell) ────────────────────────────────────────────────
# Build the ocode-desktop binary. Requires cgo and native platform SDKs:
#   macOS: Xcode Command Line Tools
#   Linux: libgtk-4-dev, libwebkitgtk-6.0-dev (or -tags gtk3: libgtk-3-dev,
#          libwebkit2gtk-4.1-dev)
#   Windows: WebView2 runtime
# See https://wails.io/docs/guides/platform-installation

# Wails only implements OpenDevTools on macOS when its private-API bridge is
# compiled in. Without this tag the View menu's "Open Developer Tools" item and
# the tray's "Open DevTools" are silent no-ops
# (wails/v3 pkg/application/mac_public_api_darwin.go). The tag selects no files
# off macOS, so it is safe to pass on every platform.
DESKTOP_TAGS := -tags "$(RELEASE_TAG_NAMES) private_mac_apis"

# Local developer builds only: record this checkout so a desktop app launched
# from Finder (cwd /) can find its own bin/remote-binaries store and source
# tree (internal/remote.devCheckout). A second -ldflags would replace LDFLAGS,
# so the -s -w flags are repeated here. Published builds never set this.
DESKTOP_LDFLAGS := -ldflags="-s -w -X 'github.com/u007/ocode/internal/remote.devCheckout=$(CURDIR)'"
DESKTOP_BUILD := go build $(DESKTOP_TAGS) $(DESKTOP_LDFLAGS) -o bin/ocode-desktop ./cmd/ocode-desktop
DESKTOP_INSTALL := go install $(DESKTOP_TAGS) $(DESKTOP_LDFLAGS) ./cmd/ocode-desktop

# macOS: Wails CGo objects may be compiled with a newer SDK; silence the
# version-mismatch linker warnings by matching the min version.
ifeq ($(shell uname), Darwin)
DESKTOP_BUILD := CGO_LDFLAGS="-mmacosx-version-min=26.0" $(DESKTOP_BUILD)
DESKTOP_INSTALL := CGO_LDFLAGS="-mmacosx-version-min=26.0" $(DESKTOP_INSTALL)
endif

# bundle-desktop-assets copies the bundled skills/plugins/model-configs next to
# the desktop main package so they can be embedded (go:embed cannot reach
# repo-root paths via ".."). The generated content is gitignored; a bare
# `go build ./cmd/ocode-desktop` still compiles against the committed .gitkeep.
bundle-desktop-assets:
	rm -rf cmd/ocode-desktop/embedded-assets
	mkdir -p cmd/ocode-desktop/embedded-assets/skills
	mkdir -p cmd/ocode-desktop/embedded-assets/.opencode/plugins
	# The directory's .gitkeep is committed so a bare `go build ./cmd/ocode-desktop`
	# compiles; recreate it after the rm -rf so this target never leaves it deleted.
	touch cmd/ocode-desktop/embedded-assets/.gitkeep
	cp -R skills/. cmd/ocode-desktop/embedded-assets/skills
	cp -R .opencode/plugins/. cmd/ocode-desktop/embedded-assets/.opencode/plugins
	# Copy every concrete (non-wildcard) model prompt. Files whose names
	# contain '*' (a disk-only wildcard catch-all, e.g. "foo*.OCODE.md")
	# are excluded: go:embed cannot embed such names, and they are not used by
	# the exact-name bundled fallback.
	find . -maxdepth 1 -name '*.OCODE.md' ! -name '*[*]*' -exec cp -f {} cmd/ocode-desktop/embedded-assets/ \;

desktop: web-build bundle-desktop-assets prepare-htr-assets models-snapshot
	$(DESKTOP_BUILD)

install-desktop: web-build desktop desktop-app
	$(DESKTOP_INSTALL)

# Velo is optional and is a separate module, cross-built from its own checkout
# for the four targets scripts/bundle-macos.sh ships (linux and darwin, amd64
# and arm64). A missing VELO_ROOT checkout is a warning and a skip, so the
# desktop build is not blocked by it; a present checkout that fails to build
# fails the target. A remote host without a system velo receives this copy; the
# watcher stays off unless the user enables it.
velo-remote-binaries:
	@if ! test -d "$(VELO_ROOT)"; then \
		echo "warning: velo source missing: $(VELO_ROOT); velo is optional, skipping velo-remote-binaries (set VELO_ROOT to the velo source checkout to bundle velo)" >&2; \
	else \
		mkdir -p "$(DESKTOP_REMOTE_DIR)"; \
		for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do \
			os=$${t%/*}; arch=$${t#*/}; \
			(cd "$(VELO_ROOT)" && CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath $(LDFLAGS) -o "$(CURDIR)/$(DESKTOP_REMOTE_DIR)/velo-$$os-$$arch" ./cmd/velo) || { echo "failed to build velo for $$os/$$arch from $(VELO_ROOT) (set VELO_ROOT to the velo source checkout)" >&2; exit 1; }; \
		done; \
	fi

# Shared prerequisites run once, even under make -j with desktop. Crossbuilds
# are sequential so any failed target stops packaging (no unchecked wait).
desktop-remote-binaries: velo-remote-binaries web-build prepare-htr-assets models-snapshot
	mkdir -p "$(DESKTOP_REMOTE_DIR)"
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $(RELEASE_TAGS) $(LDFLAGS) -o "$(DESKTOP_REMOTE_DIR)/ocode-linux-amd64" .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build $(RELEASE_TAGS) $(LDFLAGS) -o "$(DESKTOP_REMOTE_DIR)/ocode-linux-arm64" .
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build $(RELEASE_TAGS) $(LDFLAGS) -o "$(DESKTOP_REMOTE_DIR)/ocode-darwin-amd64" .
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build $(RELEASE_TAGS) $(LDFLAGS) -o "$(DESKTOP_REMOTE_DIR)/ocode-darwin-arm64" .
	@# Remote hosts are headless: -tags traytest swaps htrcli's systray tray for its
	@# in-memory stub, since the real backend needs cgo, which cannot cross-link.
	@for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do \
		os=$${t%/*}; arch=$${t#*/}; \
		(cd "$(HTRCLI_ROOT)" && CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -tags traytest $(HTRCLI_LDFLAGS) -o "$(CURDIR)/$(DESKTOP_REMOTE_DIR)/htrcli-$$os-$$arch" ./cmd/htrcli) || { echo "failed to build htrcli for $$os/$$arch from $(HTRCLI_ROOT) (set HTRCLI_ROOT to the htrcli source checkout)" >&2; exit 1; }; \
	done
	@# Keep this version plus the 4 newest others; only x.y.z folders are touched.
	@ls bin/remote-binaries | grep -E '^[0-9]+\.[0-9]+\.[0-9]+$$' | grep -vxF "$(VERSION)" | sort -Vr | tail -n +5 | while read -r v; do echo "removing old remote binaries: $$v"; rm -rf "bin/remote-binaries/$$v" || exit 1; done

## desktop-app: build and bundle ocode.app with remote CLIs (macOS only)
desktop-app: desktop desktop-remote-binaries
	./scripts/bundle-macos.sh bin/ocode-desktop bin/ocode.app "$(DESKTOP_REMOTE_DIR)" "$(VERSION)"

## signing-cert: create the one-time self-signed signing identity (macOS only).
## Without it every rebuild re-signs ad-hoc, which orphans TCC grants.
signing-cert:
	./scripts/create-dev-signing-cert.sh

# prepare-htr-assets creates the archive consumed by internal/browse/cdp's
# go:embed. It builds the sibling daemon for the selected target and copies the
# extension without modifying the sibling checkout or installing native-host
# registrations. Override HTR_GOOS/HTR_GOARCH for a release target.
prepare-htr-assets:
	@test -f "$(HTR_EXTENSION_DIR)/manifest.json" || (echo "HTR extension missing: $(HTR_EXTENSION_DIR)/manifest.json (set HTR_EXTENSION_DIR)" >&2; exit 1)
	@if [ -z "$(HTRCLI_BIN)" ]; then test -f "$(HTRCLI_ROOT)/go.mod" || (echo "htrcli source missing: $(HTRCLI_ROOT) (set HTRCLI_ROOT), or set HTRCLI_BIN to a prebuilt target binary" >&2; exit 1); else test -f "$(HTRCLI_BIN)" || (echo "prebuilt htrcli missing: $(HTRCLI_BIN)" >&2; exit 1); fi
	@command -v zip >/dev/null 2>&1 || (echo "zip is required to bundle HTR assets" >&2; exit 1)
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
		mkdir -p "$$tmp/extension" "$$tmp/htrcli"; \
		cp -R "$(HTR_EXTENSION_DIR)/." "$$tmp/extension/"; \
		find "$$tmp/extension" -name .DS_Store -type f -delete; \
		if [ -n "$(HTRCLI_BIN)" ]; then cp "$(HTRCLI_BIN)" "$$tmp/htrcli/$(HTR_GOOS)-$(HTR_GOARCH)"; else (cd "$(HTRCLI_ROOT)" && GOOS=$(HTR_GOOS) GOARCH=$(HTR_GOARCH) go build $(HTRCLI_LDFLAGS) -o "$$tmp/htrcli/$(HTR_GOOS)-$(HTR_GOARCH)" ./cmd/htrcli) || { echo "failed to build htrcli for $(HTR_GOOS)/$(HTR_GOARCH); install the sibling repo's toolchain/dependencies or provide HTRCLI_BIN" >&2; exit 1; }; fi; \
		rm -f "$(HTR_BUNDLE)"; (cd "$$tmp" && zip -qr "$(CURDIR)/$(HTR_BUNDLE)" extension htrcli); \
		echo "Prepared HTR assets for $(HTR_GOOS)/$(HTR_GOARCH)"

# Refreshes the committed htrcli DOM bundle and form kit that internal/browse/cdp
# embeds (bundle/htrcli-dom.js, bundle/formkit.js). Developer-only: the normal
# build never reads HTRCLI_ROOT, it only embeds the committed copies.
#
# Refuses a dirty htrcli checkout: the vendored code is supplied to an agent that
# can act on the user's pages, and the only automated check is the AIA_API_KEY
# blanking. Set HTRCLI_ALLOW_DIRTY=1 to vendor an unreleased local build on
# purpose (the provenance header then records that the tree differed).
HTRCLI_ALLOW_DIRTY ?=
htrcli-bundle:
	@set -e; \
	src_dom="$(HTRCLI_ROOT)/internal/cdp/bundle/htrcli-dom.js"; \
	src_kit="$(HTRCLI_ROOT)/internal/cdp/formkit.js"; \
	test -f "$$src_dom" && test -f "$$src_kit" || (echo "htrcli bundle sources missing under $(HTRCLI_ROOT) (set HTRCLI_ROOT)" >&2; exit 1); \
	dst=internal/browse/cdp/bundle; mkdir -p "$$dst"; \
	sha=$$(git -C "$(HTRCLI_ROOT)" rev-parse --short HEAD); \
	day=$$(date -u +%Y-%m-%d); \
	dirty_dom=$$(git -C "$(HTRCLI_ROOT)" status --porcelain -- internal/cdp/bundle/htrcli-dom.js); \
	dirty_kit=$$(git -C "$(HTRCLI_ROOT)" status --porcelain -- internal/cdp/formkit.js); \
	wt_dom=$$([ -n "$$dirty_dom" ] && echo yes || echo no); \
	wt_kit=$$([ -n "$$dirty_kit" ] && echo yes || echo no); \
	if [ "$(HTRCLI_ALLOW_DIRTY)" != "1" ] && { [ -n "$$dirty_dom" ] || [ -n "$$dirty_kit" ]; }; then \
		echo "htrcli bundle sources have uncommitted changes (htrcli $$sha); commit them, or re-run with HTRCLI_ALLOW_DIRTY=1 to vendor the working tree anyway" >&2; \
		exit 1; \
	fi; \
	{ printf '%s\n' \
		'// Vendored from htrcli internal/cdp/bundle/htrcli-dom.js. Do not edit by hand;' \
		'// refresh with: make htrcli-bundle' \
		"// htrcli commit: $$sha   working tree differed from commit: $$wt_dom   copied: $$day" \
		'// Deviation: the AIA_API_KEY value on line 3 is blanked to "" (htrcli gateway key,' \
		'// used only by fetch paths outside this package). No other change.'; \
	  sed '3s/\(const AIA_API_KEY = "\)[^"]*"/\1"/' "$$src_dom"; } > "$$dst/htrcli-dom.js"; \
	grep -q '^  const AIA_API_KEY = "";$$' "$$dst/htrcli-dom.js" || (echo "AIA_API_KEY line not blanked in $$dst/htrcli-dom.js" >&2; exit 1); \
	grep -En 'AIza[0-9A-Za-z_-]{35}|sk-[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}' "$$dst/htrcli-dom.js" "$$src_kit" && { echo "possible live secret in the vendored bundle; refusing to write it" >&2; exit 1; } || true; \
	{ printf '%s\n' \
		'// Vendored from htrcli internal/cdp/formkit.js. Do not edit by hand;' \
		'// refresh with: make htrcli-bundle' \
		"// htrcli commit: $$sha   working tree differed from commit: $$wt_kit   copied: $$day" \
		'// No deviations: copied verbatim.'; \
	  cat "$$src_kit"; } > "$$dst/formkit.js"; \
	echo "wrote $$dst/htrcli-dom.js and $$dst/formkit.js from htrcli $$sha"

## capture-lib: refresh the committed html-to-image UMD bundle that capture.js
## loads for local-mode annotation screenshots. Requires npm.
HTML_TO_IMAGE_VERSION := 1.11.13
capture-lib:
	@set -e; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	(cd "$$tmp" && npm pack html-to-image@$(HTML_TO_IMAGE_VERSION) --silent >/dev/null); \
	tar -xzf "$$tmp"/html-to-image-*.tgz -C "$$tmp"; \
	src="$$tmp/package/dist/html-to-image.js"; \
	test -f "$$src" || (echo "html-to-image dist missing at $$src" >&2; exit 1); \
	sha=$$(shasum -a 256 "$$src" 2>/dev/null | cut -d' ' -f1 || sha256sum "$$src" | cut -d' ' -f1); \
	{ printf '%s\n' \
		'// Vendored html-to-image (UMD dist bundle) for local-mode annotation' \
		'// screenshots. Do not edit by hand; refresh with: make capture-lib' \
		"// version: $(HTML_TO_IMAGE_VERSION)   sha256: $$sha   copied: $$(date -u +%Y-%m-%d)" \
		'// License: MIT (https://github.com/bubkoo/html-to-image). Exposes' \
		'// window.htmlToImage in the page that loads it.'; \
	  grep -v '^//# sourceMappingURL=' "$$src"; } > internal/browse/capture_lib.js; \
	echo "wrote internal/browse/capture_lib.js (html-to-image $(HTML_TO_IMAGE_VERSION), sha256 $$sha)"

## desktop-icon-windows: regenerate the committed Windows .exe icon resource
## (cmd/ocode-desktop/rsrc_windows_*.syso) from cmd/ocode-desktop/winres/.
## go build auto-links these .syso files for GOOS=windows builds on any host;
## re-run this only when the icon or winres.json metadata changes.
## Requires: go install github.com/tc-hib/go-winres@latest
desktop-icon-windows:
	cd cmd/ocode-desktop && go-winres make --in winres/winres.json --out rsrc

# ── OS-specific builds (output to project root for convenience) ──────────────

build-darwin:
	GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o $(APP)-darwin-amd64 . & \
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o $(APP)-darwin-arm64 . & \
	wait

build-linux:
	GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(APP)-linux-amd64 . & \
	GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o $(APP)-linux-arm64 . & \
	wait

build-windows:
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o $(APP)-windows-amd64.exe .

# ── Build all platforms ──────────────────────────────────────────────────────

build-all:
	$(MAKE) build-darwin & \
	$(MAKE) build-linux & \
	$(MAKE) build-windows & \
	wait

# ── Release: versioned builds in a clean directory ──────────────────────────

release: clean
	@mkdir -p $(OUTDIR)
	GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o $(OUTDIR)/$(APP)-$(VERSION)-darwin-amd64 . & \
	GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o $(OUTDIR)/$(APP)-$(VERSION)-darwin-arm64 . & \
	GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(OUTDIR)/$(APP)-$(VERSION)-linux-amd64 . & \
	GOOS=linux GOARCH=arm64 go build $(LDFLAGS) -o $(OUTDIR)/$(APP)-$(VERSION)-linux-arm64 . & \
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o $(OUTDIR)/$(APP)-$(VERSION)-windows-amd64.exe . & \
	wait
	cd $(OUTDIR) && sha256sum $(APP)-* > sha256sums.txt
	@echo "\n✅ Release $(VERSION) built in $(OUTDIR)/"

# ── Clean ────────────────────────────────────────────────────────────────────

clean:
	rm -rf $(OUTDIR)
	rm -f $(APP) $(APP)-darwin-* $(APP)-linux-* $(APP)-windows-*
	rm -rf bin/

# ── Test ─────────────────────────────────────────────────────────────────────
# Run all Go tests in the repo. Exits non-zero on any failure.
# Excludes the Jev/permission-judge tests in internal/agent (see JEV_TESTS);
# other packages run in full. Run the excluded ones with
# `make test-judges`.
# Usage: make test

JEV_TESTS = Permission|Typesafe|TypeSafe|NetworkGuard|ContentGuard|Judge|Decider|StateBudget|Clef|Discovery|DocSearch|AutoContinue|Goal

test:
	go test $$(go list ./... | grep -v '/internal/agent$$')
	go test ./internal/agent -skip '$(JEV_TESTS)'

# Permission + decision-judge (Jev/TypeSafe) tests only: permission rules, the
# auto-permission judge, network/content guards, discovery/doc_search judges,
# state budget. Faster than `make test`.
# Usage: make test-judges
test-judges:
	go test ./internal/agent -run '$(JEV_TESTS)'

# Postgres integration tests (build tag pgintegration) against a throwaway
# postgres:16 container, started with the docker CLI. Not part of `make test`,
# which needs no server.
test-postgres:
	./scripts/test-postgres.sh

# ── Models snapshot ──────────────────────────────────────────────────────────
# Regenerate the embedded models.dev snapshot (gitignored build artifact) that
# backs context-window and pricing lookups. Run after models.dev publishes new
# models/prices, or after changing the retained field set in agent.modelEntry.
# Usage: make models-snapshot

models-snapshot:
	go run ./tools/gen-models-snapshot

# ── Web UI ───────────────────────────────────────────────────────────────────

web-build:
	cd web && pnpm install && pnpm run build
	# vite's emptyOutDir clears web/dist, including the committed .gitkeep that
	# `//go:embed web/dist` needs to compile (a 100% .gitignored dist directory
	# has no other file for the directive to match). Recreate it, the same way
	# bundle-desktop-assets does for cmd/ocode-desktop/embedded-assets, so this
	# target never leaves it deleted.
	touch web/dist/.gitkeep

web-dev:
	cd web && pnpm run dev

# ── Kill processes on common ports ─────────────────────────────────────────────
# Usage: make kill-ports or make close

close: kill-ports

kill-ports:
	@echo "🔪 Killing processes on common ports..."
	@lsof -ti :4096 | xargs kill -9 2>/dev/null || true
	@lsof -ti :5173 | xargs kill -9 2>/dev/null || true
	@echo "✅ Done"

# ── Development ───────────────────────────────────────────────────────────────
# Run backend + frontend with hot reload. Requires: go, node/pnpm
# Usage: make dev

dev:
	@echo "🚀 Starting ocode development environment..."
	@echo "   Backend:  http://localhost:4096"
	@echo "   Frontend: http://localhost:5173"
	@echo "   Press Ctrl+C to stop"
	@echo ""
	@# Kill any existing processes on our ports
	@lsof -ti :4096 | xargs kill -9 2>/dev/null || true
	@lsof -ti :5173 | xargs kill -9 2>/dev/null || true
	@sleep 1
	@# Start backend in background
	@echo "📦 Starting Go backend..."
	@go run . serve --port 4096 &
	@sleep 2
	@# Start frontend in background
	@echo "🎨 Starting Vite frontend..."
	@cd web && pnpm run dev &
	@# Wait for both
	@wait

# ── Production build + serve ──────────────────────────────────────────────────
# Build web UI and run the Go server with embedded assets
# Usage: make production

production: web-build
	@echo "🏗️  Building Go binary with embedded web assets..."
	go build -o $(APP) .
	@echo "🚀 Starting production server on http://localhost:4096"
	@./$(APP) serve --port 4096

# ── Skill audit ─────────────────────────────────────────────────────────────
# Report skills that haven't been reviewed recently.
# Usage: make skill-audit

.PHONY: skill-audit
skill-audit:
	@echo "=== Skills last edited >14 days ago ==="
	@found=0; \
	for f in skills/*/SKILL.md; do \
	  d=$$(git log -1 --format=%cs -- "$$f" 2>/dev/null); \
	  if [ -z "$$d" ]; then d="never"; fi; \
	  if [ "$$d" = "never" ]; then \
	    echo "  ⚠️  $$f (never committed)"; \
	    found=1; \
	  else \
	    now=$$(date +%s); \
	    ts=$$(date -j -f "%Y-%m-%d" "$$d" +%s 2>/dev/null || date -d "$$d" +%s 2>/dev/null); \
	    if [ -n "$$ts" ]; then \
	      age=$$(( (now - ts) / 86400 )); \
	      if [ $$age -gt 14 ]; then \
	        echo "  ⚠️  $$f ($$age days old)"; \
	        found=1; \
	      fi; \
	    fi; \
	  fi; \
	done; \
	if [ $$found -eq 0 ]; then echo "  ✅ All skills are current."; fi
	@echo ""
	@echo "=== Changes since skill last edited ==="
	@for f in skills/*/SKILL.md; do \
	  d=$$(git log -1 --format=%cs -- "$$f" 2>/dev/null); \
	  if [ -n "$$d" ]; then \
	    skill=$$(basename $$(dirname "$$f")); \
	    case "$$skill" in \
	      ocode-agent-architecture) pkgs="internal/agent/";; \
	      ocode-tools) pkgs="internal/tool/ internal/agent/permissions.go";; \
	      ocode-tui) pkgs="internal/tui/";; \
	      ocode-permissions) pkgs="internal/agent/permissions.go internal/agent/agent_permissions.go internal/config/ocodeconfig.go";; \
	      custom-model-prompt) pkgs="internal/agent/context.go internal/agent/prompt.go";; \
	      ocode-usage) pkgs="internal/tui/ internal/config/ internal/agent/";; \
	      team-onboarding) pkgs="internal/ internal/tui/ internal/agent/ internal/tool/";; \
	      *) pkgs="";; \
	    esac; \
	    if [ -n "$$pkgs" ]; then \
	      changes=$$(git log --oneline --since="$$dT00:00:00" -- $$pkgs 2>/dev/null | wc -l); \
	      changes=$$(echo $$changes | tr -d ' '); \
	      if [ "$$changes" -gt 0 ] && [ "$$changes" != "0" ]; then \
	        echo "  📝 $$skill: $$changes change(s) in $$pkgs since $$d"; \
	      fi; \
	    fi; \
	  fi; \
	done

# ── Docker ─────────────────────────────────────────────────────────────────
# Build and run ocode inside Docker with volume mounts for config + data.
#
# Prerequisites: Docker Engine + Docker Compose v2
#
# Required host directories (created automatically on first run):
#   ~/.config/opencode/      — opencode.json + ocodeconfig.json
#   ~/.local/share/opencode/ — sessions, auth, usage records
#
# Usage:
#   make docker       # build + launch TUI interactively
#   make docker-serve # build + start web server on :4096
#   make docker-run   # run a headless command (set ARGS="..."):
#                     #   make docker-run ARGS="run --model claude-sonnet-4 'hello'"
#   make docker-build # build the image without running
# ─────────────────────────────────────────────────────────────────────────────

docker-build:
	@echo "🔨 Building ocode Docker image..."
	docker compose build

docker: docker-build
	@echo "🚀 Launching ocode TUI in Docker..."
	@echo "   Config:  ~/.config/opencode/ → container"
	@echo "   Data:    ~/.local/share/opencode/ → container"
	@echo "   Project: $(shell pwd) → /workspace"
	@echo ""
	docker compose run --rm ocode

docker-serve: docker-build
	@echo "🚀 Starting ocode web server on http://localhost:4096"
	docker compose up -d ocode-serve
	@echo "   Logs: docker compose logs -f ocode-serve"
	@echo "   Stop: docker compose down"

docker-run: docker-build
	@echo "🚀 Running: ocode $(ARGS)"
	docker compose run --rm ocode $(ARGS)

# ── Docker Cross-Compilation (macOS, Linux & Windows desktop) ─────────────
# Build ocode desktop binaries for all platforms. macOS is built locally
# (Docker can't cross-compile for macOS — needs native Apple frameworks).
# Linux and Windows are built via Docker.
#
# Usage:
#   make docker-desktop-darwin    # macOS amd64 + arm64 (local build)
#   make docker-desktop-linux     # Linux amd64 desktop binary
#   make docker-desktop-linux-arm # Linux arm64 desktop binary (requires QEMU)
#   make docker-desktop-windows   # Windows amd64 desktop binary
#   make docker-desktop-all       # All desktop targets (macOS + Linux + Windows)
#   make docker-release           # Alias for docker-desktop-all
# ─────────────────────────────────────────────────────────────────────────────

docker-desktop-darwin:
	@echo "🔨 Building macOS desktop binaries (local build)..."
	@mkdir -p release
	$(MAKE) web-build bundle-desktop-assets
	CGO_ENABLED=1 CGO_LDFLAGS="-mmacosx-version-min=26.0" GOOS=darwin GOARCH=amd64 \
	    go build -tags private_mac_apis $(LDFLAGS) -o release/ocode-desktop-darwin-amd64 ./cmd/ocode-desktop
	CGO_ENABLED=1 CGO_LDFLAGS="-mmacosx-version-min=26.0" GOOS=darwin GOARCH=arm64 \
	    go build -tags private_mac_apis $(LDFLAGS) -o release/ocode-desktop-darwin-arm64 ./cmd/ocode-desktop
	@test -s release/ocode-desktop-darwin-amd64 || (echo "❌ macOS amd64 build failed" && exit 1)
	@test -s release/ocode-desktop-darwin-arm64 || (echo "❌ macOS arm64 build failed" && exit 1)
	@chmod +x release/ocode-desktop-darwin-*
	@echo "✅ Built: release/ocode-desktop-darwin-amd64 ($$(du -h release/ocode-desktop-darwin-amd64 | cut -f1))"
	@echo "✅ Built: release/ocode-desktop-darwin-arm64 ($$(du -h release/ocode-desktop-darwin-arm64 | cut -f1))"

docker-desktop-linux:
	@echo "🔨 Building Linux amd64 desktop binary via Docker..."
	@mkdir -p release
	docker build -f Dockerfile.cross --target linux-desktop-out -o release/ .
	@test -s release/ocode-desktop-linux-amd64 || (echo "❌ Build failed: binary not found or empty" && exit 1)
	@chmod +x release/ocode-desktop-linux-amd64
	@echo "✅ Built: release/ocode-desktop-linux-amd64 ($$(du -h release/ocode-desktop-linux-amd64 | cut -f1))"

docker-desktop-linux-arm:
	@echo "🔨 Building Linux arm64 desktop binary via Docker (QEMU emulation)..."
	@mkdir -p release
	docker buildx build --platform linux/arm64 -f Dockerfile.cross --target linux-desktop-arm-out -o release/ .
	@test -s release/ocode-desktop-linux-arm64 || (echo "❌ Build failed: binary not found or empty" && exit 1)
	@chmod +x release/ocode-desktop-linux-arm64
	@echo "✅ Built: release/ocode-desktop-linux-arm64 ($$(du -h release/ocode-desktop-linux-arm64 | cut -f1))"

docker-desktop-windows:
	@echo "🔨 Building Windows amd64 desktop binary via Docker..."
	@mkdir -p release
	docker build -f Dockerfile.cross --target windows-desktop-out -o release/ .
	@test -s release/ocode-desktop-windows-amd64.exe || (echo "❌ Build failed: binary not found or empty" && exit 1)
	@echo "✅ Built: release/ocode-desktop-windows-amd64.exe ($$(du -h release/ocode-desktop-windows-amd64.exe | cut -f1))"

build-desktop-all:
	@echo "🔨 Building all desktop binaries..."
	@mkdir -p release
	@# Build macOS locally (Docker can't cross-compile for macOS)
	$(MAKE) docker-desktop-darwin
	@# Build Linux + Windows via Docker
	docker build -f Dockerfile.cross --target output -o release/ .
	@test -s release/ocode-desktop-darwin-amd64 || (echo "❌ macOS amd64 binary missing" && exit 1)
	@test -s release/ocode-desktop-darwin-arm64 || (echo "❌ macOS arm64 binary missing" && exit 1)
	@test -s release/ocode-desktop-linux-amd64 || (echo "❌ Linux amd64 binary missing" && exit 1)
	@test -s release/ocode-desktop-linux-arm64 || (echo "❌ Linux arm64 binary missing" && exit 1)
	@test -s release/ocode-desktop-windows-amd64.exe || (echo "❌ Windows binary missing" && exit 1)
	make desktop-app
	@chmod +x release/ocode-desktop-darwin-* release/ocode-desktop-linux-*
	@echo "✅ Built all desktop binaries:"
	@ls -lh release/ocode-desktop-*
	open release/

# Alias for backward compatibility with the plan
docker-release: build-desktop-all

install-all: install install-desktop

debug-desktop:
	bash scripts/capture-desktop-hang.sh

install-excel:
	cd excel-addin && make install-excel

# ── Restart the macOS desktop app ────────────────────────────────────────────
# Close the running ocode.app (graceful, then forced) and relaunch it.
# Usage: make restart-app
restart-app:
	./scripts/restart-app.sh
