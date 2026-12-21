# VERSION holds the version of the next release; see CONTRIBUTING.md, "Releasing".
VERSION     := $(shell cat VERSION)
VERSION_VAR := rawconv/internal/version.Version
# Local builds are marked so they are never mistaken for a release.
LDFLAGS     := -X=$(VERSION_VAR)=$(VERSION)-dev
# Several cgo packages link the Objective-C library; Apple's linker warns
# about every one after the first.
ifeq ($(shell uname),Darwin)
LDFLAGS     += -extldflags=-Wl,-no_warn_duplicate_libraries
endif
# Named like the release archives: macos-arm64, windows-amd64...
PLATFORM    := $(subst darwin,macos,$(shell go env GOOS))-$(shell go env GOARCH)
FFMPEG_DIR  := third_party/ffmpeg/$(PLATFORM)
DIST_DIR    := dist

.PHONY: build gui cli dev test ffmpeg dist clean

build: gui cli

gui:
	go build -ldflags "$(LDFLAGS)" -o bin/rawconv .

cli:
	go build -ldflags "$(LDFLAGS)" -o bin/rawconv-cli ./cmd/rawconv-cli
	go build -ldflags "$(LDFLAGS)" -o bin/prrinfo ./cmd/prrinfo

# Builds and opens the app with the ffmpeg in $(FFMPEG_DIR), building that
# first on a platform the repository has none for. Statistics are on, as in a release, and still
# need consent; their events carry the -dev version.
dev: gui | $(FFMPEG_DIR)/ffmpeg
	RAWCONV_STATISTICS=1 RAWCONV_FFMPEG_DIR="$(CURDIR)/$(FFMPEG_DIR)" bin/rawconv

$(FFMPEG_DIR)/ffmpeg:
	$(MAKE) ffmpeg

test:
	go vet ./...
	go test -ldflags "$(LDFLAGS)" ./...

# Static LGPL ffmpeg/ffprobe with only what rawconv needs, into $(FFMPEG_DIR).
# Only to try a change to the script: the committed ones come from ffmpeg.yml.
ffmpeg:
	scripts/build-ffmpeg.sh $(FFMPEG_DIR)

# Release archive for this platform, with ffmpeg bundled, into $(DIST_DIR)
# (needs: go install fyne.io/tools/cmd/fyne@latest).
dist:
	scripts/package.sh $(VERSION)-dev $(FFMPEG_DIR) $(DIST_DIR)

clean:
	rm -rf bin $(DIST_DIR)
