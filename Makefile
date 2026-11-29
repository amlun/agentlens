GO ?= go
PYTHON ?= python3
OUTPUT ?= build
NATIVE_OUTPUT ?= .work/native
ARTIFACTS_OUTPUT ?= .work/release-assets
WEBSITE_OUTPUT ?= .work/website/AgentLens-website.zip
PLATFORM ?= darwin/arm64,darwin/amd64
ARCHITECTURES ?= arm64 amd64
VERSION ?= 0.1.0
ARGS ?=

.DEFAULT_GOAL := help
.PHONY: help dev run cli test vet fmt-check check scripts-test build release native-build package-macos macos-artifacts website-check website-package

help:
	@printf '%s\n' \
	  'make dev                  Run the MyGo desktop development server (Bun or Node >=22.6)' \
	  'make run                  Run the native Go desktop app' \
	  'make cli ARGS="list"      Run a CLI command' \
	  'make test                 Run all Go tests' \
	  'make check                Check gofmt, vet and offline packaging tests' \
	  'make scripts-test         Run offline packaging/config/signature tests' \
	  'make build                Build a production executable in .work/bin/' \
	  'make release              Build two verified local ZIPs in build/ (arm64 + amd64)' \
	  'make native-build         Keep unarchived local apps in .work/native/' \
	  'make package-macos        Build local ad-hoc app + DMG in .work/native/' \
	  'make macos-artifacts      Verify/archive retained apps into .work/release-assets/' \
	  'make website-check        Validate the existing static website' \
	  'make website-package      Create the static website ZIP in .work/website/' \
	  'Official signed tag releases: see .github/RELEASING.md'

dev:
	$(GO) tool mygo dev

run:
	$(GO) run ./cmd/agentlens

cli:
	$(GO) run ./cmd/agentlens $(ARGS)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt-check:
	@files="$$(gofmt -l $$(find cmd internal scripts -type f -name '*.go'))"; \
	  if [ -n "$$files" ]; then printf 'Run gofmt on:\n%s\n' "$$files"; exit 1; fi

scripts-test:
	$(PYTHON) -B -m unittest discover -s scripts -p 'test_*.py'
	$(GO) test ./scripts
	bash -n scripts/build-signed-macos.sh

check: fmt-check vet scripts-test

build:
	mkdir -p .work/bin
	CGO_ENABLED=0 $(GO) build -trimpath -tags mygo_noinspector,mygo_nodownload -ldflags="-s -w -X github.com/egoist/mygo.production=1" -o .work/bin/agentlens ./cmd/agentlens

# Final local packages only. The script verifies both ZIPs before replacement,
# cleans intermediate .app bundles, and never consumes signing/updater secrets.
release:
	$(PYTHON) -B scripts/package-local.py --go "$(GO)" --version "$(VERSION)" --platform "$(PLATFORM)" --output "$(OUTPUT)"

# Explicit advanced local modes; not part of the default two-ZIP release.
native-build:
	CGO_ENABLED=0 AGENTLENS_VERSION="$(VERSION)" AGENTLENS_SIGNING_IDENTITY=- \
	  AGENTLENS_NOTARY_PROFILE= AGENTLENS_NOTARY_KEYCHAIN= \
	  MYGO_UPDATER_PUBLIC_KEY= MYGO_UPDATER_PRIVATE_KEY= \
	  $(GO) tool mygo build -platform "$(PLATFORM)" -o "$(NATIVE_OUTPUT)" -sign - -skip-dmg -skip-notarize

package-macos:
	CGO_ENABLED=0 AGENTLENS_VERSION="$(VERSION)" AGENTLENS_SIGNING_IDENTITY=- \
	  AGENTLENS_NOTARY_PROFILE= AGENTLENS_NOTARY_KEYCHAIN= \
	  MYGO_UPDATER_PUBLIC_KEY= MYGO_UPDATER_PRIVATE_KEY= \
	  $(GO) tool mygo build -platform "$(PLATFORM)" -o "$(NATIVE_OUTPUT)" -sign - -skip-notarize

# Advanced staging still refuses stale assets. Default release replaces only its
# own stable ZIP names and leaves no SHA256SUMS/app/version copies in build/.
macos-artifacts:
	MYGO_UPDATER_PUBLIC_KEY= $(PYTHON) -B scripts/package-macos.py --input "$(NATIVE_OUTPUT)" \
	  --output "$(ARTIFACTS_OUTPUT)" --architectures $(ARCHITECTURES) --version "$(VERSION)" --mode adhoc

website-check:
	$(PYTHON) -B scripts/package-website.py --check

website-package:
	$(PYTHON) -B scripts/package-website.py --output "$(WEBSITE_OUTPUT)"
