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
FFMPEG_DIR  := third_party/ffmpeg
DIST_DIR    := dist

.PHONY: build gui cli dev test ffmpeg dist clean

build: gui cli

gui:
	go build -ldflags "$(LDFLAGS)" -o bin/rawconv .

cli:
	go build -ldflags "$(LDFLAGS)" -o bin/rawconv-cli ./cmd/rawconv-cli
	go build -ldflags "$(LDFLAGS)" -o bin/prrinfo ./cmd/prrinfo

# Builds and opens the app with the ffmpeg in $(FFMPEG_DIR), building that
# first if it is not there yet. Statistics are on, as in a release, and still
# need consent; their events carry the -dev version.
dev: gui | $(FFMPEG_DIR)/ffmpeg
	RAWCONV_STATISTICS=1 RAWCONV_FFMPEG_DIR="$(CURDIR)/$(FFMPEG_DIR)" bin/rawconv

$(FFMPEG_DIR)/ffmpeg:
	$(MAKE) ffmpeg

test:
	go vet ./...
	go test -ldflags "$(LDFLAGS)" ./...

# Static LGPL ffmpeg/ffprobe with only what rawconv needs, into $(FFMPEG_DIR).
ffmpeg:
	scripts/build-ffmpeg.sh $(FFMPEG_DIR)

# Release archive for this platform, with ffmpeg bundled, into $(DIST_DIR)
# (needs `make ffmpeg` and: go install fyne.io/tools/cmd/fyne@latest).
dist:
	scripts/package.sh $(VERSION)-dev $(FFMPEG_DIR) $(DIST_DIR)

clean:
	rm -rf bin $(DIST_DIR)
