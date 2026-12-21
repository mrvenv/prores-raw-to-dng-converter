# Contributing

Thank you for helping. You do not need to write code: a short ProRes RAW clip
from a [camera that is not checked yet](README.md#cameras), or a bug report with
the app's log, is just as useful. Send either through
[Issues](https://github.com/mrvenv/prores-raw-to-dng-converter/issues/new/choose).

The rest of this file is for working on the code. The coding rules are in
[AGENTS.md](AGENTS.md) and apply to people and coding agents alike.

- [Building](#building)
- [Sending a change](#sending-a-change)
- [Layout](#layout)
- [How a conversion works](#how-a-conversion-works)
- [Smaller ProRes RAW](#smaller-prores-raw)
- [Compression internals](#compression-internals)
- [Statistics](#statistics)
- [Website](#website)
- [Releasing](#releasing)

## Building

Requirements:

* Go (version in `go.mod`) and a C compiler: the GUI uses cgo/OpenGL (Xcode
  command line tools on macOS, MinGW-w64 on Windows, `libgl1-mesa-dev xorg-dev
  libxkbcommon-dev libwayland-dev` on Linux: the GUI supports both X11 and Wayland).
* ffmpeg 8.0+ with the `prores_raw` decoder. The minimal one the
  releases bundle is in `third_party/ffmpeg/<platform>`.

```sh
make build            # bin/rawconv (GUI), bin/rawconv-cli, bin/prrinfo
make test
make dev              # build and open the app with the bundled ffmpeg
go run ./cmd/prrinfo -n 1 clip.mov   # frame header and derived DNG colour, no ffmpeg needed
```

ffmpeg is found only by `ffmpeg.Find`, in this order: `$RAWCONV_FFMPEG_DIR`,
next to the executable, its `ffmpeg/` subdirectory, `../Resources` of the app
bundle, `$PATH`, `/opt/homebrew/bin`, `/usr/local/bin`, `/opt/local/bin`.

Every ffmpeg and ffprobe process is started with `ffmpeg.Command`, never
`exec.Command` directly. On Windows it starts the process with
`CREATE_NO_WINDOW`: the GUI is a windowed app without a console, so Windows
would otherwise open a terminal window for each ffmpeg a conversion runs.

## Sending a change

Open the pull request against `dev`. Before that:

- `gofmt -l .` prints nothing;
- `go vet ./...` and `go test -race ./...` pass;
- a change to the conversion path is tried on a few frames of a real clip
  (`rawconv-cli -frames 5`);
- docs match the new behaviour, including the screenshots in `docs/images/` when a window
  changes;
- no sample clips or converted frames are committed.

## Layout

| Path | What it is |
| --- | --- |
| `main.go` | Starts the desktop app |
| `internal/gui` | The app (Fyne): `app.go` UI text and running a conversion, `window.go` the panes, `cliplist.go` and `estimate.go` the clip list and expected sizes, `picker.go` file dialogs, `preview.go` the preview, `timeline.go` and `timelinebar.go` moving through the clip, playing it and picking a part, `strength.go` the filters' check boxes and sliders, `support.go` the support strip, `statistics.go` consent to statistics |
| `internal/gui/native` | What Fyne does not offer, per system: a window as large as the screen, trackpad pinches |
| `cmd/rawconv-cli` | Command-line converter |
| `cmd/prrinfo` | Debug tool: ProRes RAW frame headers and the DNG colour tags derived from them |
| `internal/convert` | The pipeline; `sequence.go` and `framewriter.go` CinemaDNG output, `recompress.go` ProRes RAW output, `rawclip.go` where its frames come from, `format.go` output formats, `exposure.go` the exposure setting, `meta.go` camera metadata and `metadata.json`, `finished.go` skipping finished clips, `preview.go`, `player.go` and `render.go` the preview, `crop.go` the part of the picture |
| `internal/media` | What a clip is: `Probe`, `Source`, which reads one, and `Range`, a part of one |
| `internal/color` | `color.go` a ProRes RAW header's colour as DNG tags, `header.go` the way back, `auto.go` measured white balance and exposure, `camera.go` exposure offsets per camera |
| `internal/cdng` | A folder of DNG frames as a clip: a `media.Source`, its frames as ProRes RAW packets, and the movie made of them |
| `internal/wav` | Reading PCM WAV files |
| `internal/prr` | ProRes RAW frames (`prrf` packets): header, tiles, quantised coefficients in both directions, an inverse DCT and small drafts for the preview, and cropping by tiles; ported from FFmpeg |
| `internal/transrate` | Making ProRes RAW frames smaller: requantisation, rate-distortion optimisation, target sizes |
| `internal/mov` | Copying a QuickTime file with other video samples, cutting out a part (`cut.go`, `cuttrack.go`), and making one from nothing (`create.go`) |
| `internal/noise` | Poisson-Gaussian noise of the sensor, measured from a frame |
| `internal/testclip` | ProRes RAW packets and movies of noise for tests |
| `internal/dng` | CinemaDNG frames; `dng.go` the writer, `read.go` the reader, `tiles.go` lossless and curve modes, `dct.go` the Resolve modes, `restore.go` a frame as a reader gets it back |
| `internal/disk` | Free space of a folder's disk, and recognising a full one |
| `internal/telemetry` | What usage statistics hold, and sending them to Umami |
| `internal/ljpeg` | Lossless JPEG (T.81 SOF3) codec |
| `internal/dctjpeg` | 12-bit DCT JPEG (T.81 SOF1) codec |
| `internal/jpegbits` | What both JPEG codecs share: markers, Huffman tables, bit I/O |
| `internal/timecode` | SMPTE timecode and its DNG BCD encoding |
| `internal/ffmpeg` | Finding ffmpeg/ffprobe, probing clips and running the streams a conversion reads |
| `internal/version` | The version linked in at build time |
| `.github/ISSUE_TEMPLATE` | Forms for bug and camera reports |

## How a conversion works

```
clip.mov ──ffmpeg -c copy──▶ packets ──▶ prr.ParseHeader (WB, matrix, levels, gain)
        └─ffmpeg decode───▶ bayer_rggb16le ──▶ dng.Write ──▶ clip_12bit/clip_12bit_000000.dng …
        └─ffmpeg audio────▶ clip_12bit/clip_12bit.wav
```

`convert.Convert` probes the clip and runs two ffmpeg processes: one copies the
raw `prrf` packets, whose headers give each frame's black and white levels,
white balance, colour matrix and gain; the other decodes to `bayer_rggb16le`
with `-thread_type slice` (before 9.1 ffmpeg's default frame threading keeps the
`prores_raw` decoder on one core).
Frames are paired by index and written by a worker pool.

Colour: the header's camera→XYZ matrix is inverted into `ColorMatrix1`,
`AsShotNeutral` is the inverse white balance, and `BaselineExposure` is
`log2(gain)`. That is how Apple applies the gain: its own render of a GH7 and
an A7S III clip measures within 0.15 stops of it. Judge
exposure in Resolve: other software, Finder's Quick Look included, does not add
what Resolve adds to some cameras, so it shows GH7 frames about 4 stops dark.

Resolve treats some cameras differently. It recognises a Panasonic GH7 by the
camera name in the DNG, decodes it to a log image and adds about 4 stops.
`cameraExposureOffsets` (`color/camera.go`) holds the stops to add per checked
camera, -4 for the GH7; any other camera gets `standardExposureOffset`, 0. The
user's `Options.ExposureOffset` is added on top. To check a new camera, convert a
frame, change its camera name and open both in Resolve: if one is flat and the
other is not, Resolve treats the camera specially and it needs an offset.

When the first frame's header has no usable white balance or gain,
`color.Measure` (`color/auto.go`) measures them from that frame's pixels once, for
the whole clip: white balance by grey world (the average colour, without
clipped and near-black sensels, is neutral), exposure so the median green
lands where it does on the checked clips (`autoMidGreyStops`), within 4
stops of their typical `BaselineExposure`. A header's own values always win;
the log warns when auto was used. On the GH7 and Sony samples auto exposure
lands within 0.25 stops of the header's, auto white balance within 0.3 stops
(grey world drifts when one colour fills the frame).

A finished conversion is recorded last, as `conversion` in `metadata.json`: source
size and date, settings, rawconv version, frame count. `FinishedFrames` skips a
clip when that record matches and every file is there. The version is part of it,
so a release that changes the output converts again; `go run` builds all count as
`dev`, so use `-force` while working on the pipeline.

## Smaller ProRes RAW

```
clip.mov ──mov.Parse──▶ packets ──▶ transrate.Analyze ──▶ Fit ──▶ Encode ──▶ mov.Writer ──▶ clip_prores-raw-50pct.mov
```

With `FormatProResRAW`, `recompress` reads the file itself, not through a `Source`:
it copies the container byte for byte. No sensels are decoded. Each tile's coefficients are
read, quantised more coarsely (a larger `Scale` in the tile header) and coded with
the same codebooks.

**Rate control** (`transrate/frame.go`). Every tile is measured at a ladder of
scales: its exact size, and the squared error of its dequantised coefficients. `Fit`
picks the scale that minimises `D + λR` in each tile and searches for the `λ` whose
frame fits the budget. To save time, one tile in eight is measured at all scales and the
rest only at those picked near that `λ`; if that cannot reach the budget, all are
measured. `Budget` gives each frame a share in proportion to its source size and
spreads what earlier frames left over. Sizes are settled in frame order, so the file
does not depend on timing or the number of cores.

**Tuning** (`transrate/tuning.go`) changes what `D` counts; the budget stays. The error
is summed per 8x8 block, in codes of the linearisation curve.

- `Texture` (psy-RD) adds its strength times `(A - A')² / 63`, where `A` and `A'` are the sums of the AC
  coefficients' sizes before and after. Encoders such as x264 compare energies or Hadamard
  sums; squared sizes would mostly react to strong edges here. A tile has only its scale
  to choose, so the effect is small. A `textureStrength` of 4 made midtones rougher
  than the source.
- `Noise` divides `D` by the power `NoiseStrength` of the variance of the sensor's noise, `Gain * signal + Floor`, at
  the block's brightness, taken through the slope of the curve (`prr.Frame.Linear`).
  `noise.Measure` fits it to the flattest patches of the first frame. Only a `rawClip`
  with sensels, a CinemaDNG folder, has it: quantisation has already cut the noise of a
  ProRes RAW packet. With both on, texture counts only above what noise alone would give.

At 1.3 bits a sensel, on a frame of a GH7 and one of a Sony clip, `Noise` cut the error in
the brightest areas, measured in units of the noise, by 40 to 60%; midtones got up to 25%
worse. These DNG frames were made from ProRes RAW, not by a camera.

**Bitstream** (`internal/prr`). Coding a GH7 clip's own coefficients again gives the
same bytes; Atomos recorders end about 4% of tiles with a spare code, so there only
the coefficients match. Two things to know:

- After the last non-zero coefficient the stream just stops, and zeros pad the byte.
  FFmpeg before 9.1 reads that padding as extra coefficients of +1, so its picture
  differs in a few blocks, more so in a clip we made smaller. We end tiles as cameras
  do.
- FFmpeg before 9.1 also adds 1 to every DC coefficient. We requantise DC without
  it: Apple's own render of a clip and its half-size copy have the same mean colour
  within 0.15 of 255 levels.

`rawconv-cli -passthrough-test` checks a real clip: every coefficient must survive
requantisation to its own scale.

**Container** (`internal/mov`). Everything but the video samples is copied and all
chunk offsets are moved along; `stsz` is rewritten, `stco` becomes `co64` when the file
may pass 4 GB. The `standard` target also changes the codec tag to `aprn`. Its
bitrate, `standardBitsPerSensel`, was measured on one GH7 clip. Fragmented files and
clips that refer to other files are refused.

**Parts of a clip.** `Options.Range` works for both formats. For CinemaDNG ffmpeg starts
at the frame (`Tools.seek`): with `-noaccurate_seek` and a time in the middle of the frame it is
exact, as every frame is a key frame. For ProRes RAW `mov.Cutter` writes a new file: the
frames, whatever the other tracks have in that time, and new sample tables. Edit lists are
dropped, so a track whose list does more than play it from the start is refused. The
timecode sample gets the number of the new first frame.

**Crop** (`prr.Crop`, `convert.Crop`). Tiles are coded on their own, so those outside are
left out, and the size in the header and the table of tile sizes are rewritten. A row is
full tiles (`tileUnit << tileAlign` sensels) and then halves, quarters and so on for the rest; the crop
starts at a full tile and may end at any, as the decoder derives this layout from the
width alone. The camera's own crop margins stay on the sides that are kept. CinemaDNG
output is cut from the decoded frame along the same lines, so both formats show the same.

The `lossless` target skips `transrate` and copies the packets.

**From CinemaDNG** (`internal/cdng`). A folder of DNG frames has no packets, so each
frame is first encoded finely (`packetScale`, `prr.NewFrame`) and then goes the same
way as a packet of a movie: `convert.rawClip` hides the difference. The size of the
source is that of its files. `color.ToHeader` turns the DNG's colour tags back into a
frame header, without the per-camera offset if rawconv wrote the DNG. `mov.Creator`
makes the movie: video, a timecode track, and the folder's WAV as big-endian PCM in
pieces of a second.

The tags that describe the shot go into the movie from the `metadata.json` next to the
frames or, without it, from the DNG's camera name (`cdng/metadata.go`). Without the camera's
tags, DaVinci Resolve shows a GH7 clip in HLG and not V-Log. Binary tags, such as Apple's
white balance tables by colour temperature, are not kept: ffprobe reads them as empty.

## Preview

`LoadPreview` reads the first frame, the one ratio modes are calibrated on.
`Preview.Restore` compresses it exactly as a conversion would and `dng.Restore`
undoes it, so the picture shows the real loss. `Preview.Render` draws only the
visible part: averaged CFA quads when zoomed out, bilinear demosaicing at 100% and
more, then the header's matrix, white balance and `log2(gain)` to sRGB. Midtones
match Apple's own thumbnail within 0.2 stops on the GH7 and Sony samples.
Highlights above display white are compressed, not cut off (`shoulder`), so white
means the sensor clipped. For ProRes RAW `RestoreProResRAW` recompresses the packet and
decodes it with `prr`'s own inverse DCT, which gives the same sensels as FFmpeg. The per-camera exposure offset is left out, because it
only makes up for what Resolve adds.

`convert.Player` reads any frame from the file itself, as starting ffmpeg for each one is
too slow to play a clip. While the picture moves it shows a `prr.Draft`: the coefficients
of a tile are stored by frequency, so decoding stops after the lowest 4 or 16 of 64, and a
smaller inverse DCT makes 2x2 or 4x4 pixels of a block. On a 2019 6-core Intel laptop a GH7
5.7K clip decodes at about 9 frames per second in full, 28 as a large draft and 90 as a
small one; playback changes to small drafts when large ones are late.

## Compression internals

Ratios are against uncompressed 12-bit raw. A ratio mode is calibrated once,
on the clip's first frame, and that setting is used for every frame, so
quality does not flicker.

**Lossless JPEG modes** (`tiles.go`): 256x256 tiles, each coded as lossless
JPEG of pixel pairs so a predictor sees one CFA colour. The curve modes map
samples through a square-root curve starting just below black, undone by
`LinearizationTable`; on it photon noise is equal at every brightness.
`12bit` has 4096 codes; `3:1`/`5:1`/`8:1` get fewer from `CalibrateLevels`,
never below `noiseFloorLevels` (curve step at most twice the measured noise),
because coarser steps posterise and white balance turns that into colour
blotches. Every curve mode declares 12 bits with a full 4096-entry table:
macOS renders frames under 8 bits black and Resolve garbled an 8-bit frame
with a short table.

With `Frame.Noise` (`Options.NoiseAware`) the root becomes the generalised Anscombe
transform: `Floor/Gain` is added under it, so read noise is equal at every brightness too.
The curve starts `curveFootroom` below black, which already lifts the signal that much, so
a clip with little read noise, such as our GH7 sample, keeps the same curve.

**Texture** (`dctjpeg/texture.go`, `Options.Texture`): psy-RD for the Resolve modes.
Coefficients that were rounded down are rounded up, the closest first, while the texture
that brings back is worth the error and the bits, and never past the contrast the block
had. `CalibrateQuant` runs with it, so the ratio stays and the table gets coarser. At
`resolve-12:1` it kept about 45% of the contrast of grain in shadows instead of 35%, with
an error 11 to 18% larger; at `resolve-5:1` it changed next to nothing. With a noise model,
only texture above the noise counts.

**Resolve modes** (`dct.go`): the 12-bit curve as DCT JPEG (SOF1), quantised
with T.81 table K.1 scaled by `CalibrateQuant`. DNG allows DCT only for
demosaiced images; Resolve reads it in CFA tiles anyway. The layout copies
CinemaDNG files Resolve is known to read: tiles half the frame wide and 304
rows high, `BitsPerSample` 16, each tile one two-component JPEG of half its
rows, so a JPEG row holds two CFA rows and every 8x8 block sees one CFA colour.
macOS and Adobe show these frames black.

## Statistics

After each conversion the desktop app sends one `conversion` event to the
project's Umami server, if the user agreed (`internal/gui/statistics.go`; the answer is kept
in the `statistics` preference). `telemetry.Conversion` is the whole list of what
is sent, and [docs/PRIVACY.md](docs/PRIVACY.md) promises it to users: change both
together. Never add anything that identifies a person or their footage; error
texts contain paths, so only the kind of error is sent.

Events go to the same Umami website as the project site's visits
(`defaultWebsite` in `internal/telemetry/telemetry.go`), under the hostname `app`:
filter by it to see one without the other. Local builds, whose version ends in
`dev`, neither ask nor send unless `RAWCONV_STATISTICS` is set, as `make dev` does;
their events carry that version. The CLI sends nothing:
it runs in scripts, where there is nobody to ask.

## Website

GitHub Pages builds the site from `docs/` with Jekyll; there is no build step of
our own. `index.html` is the landing page, `_layouts/doc.html` wraps every `.md`
file as a page, `site/` holds the styles and the script. `_includes/analytics.html`
loads Umami (visit counts) on every page. The `google-site-verification` tag in
`index.html` proves to Google Search Console that the site is ours: keep it. The
`jekyll-sitemap` plugin (`_config.yml`) writes `sitemap.xml` with every page. So
the docs are written once and shown both on GitHub and on the site:

- link to files outside `docs/` by their full GitHub URL: they are not on the site;
- GitHub-only Markdown, such as `> [!WARNING]`, does not work there;
- a new doc is added to the menus in `_layouts/doc.html` and `index.html`.

The landing page's download links come from the newest release on GitHub, so a
release needs no change to the site.

## Releasing

rawconv is built and published by GitHub Actions. Nobody builds a release by
hand: a push to `main` or `dev` is the release.

**For now the automatic triggers are commented out** (`on:` in both
workflows): CI and Release run only by hand, from the Actions tab → Run
workflow, picking `main` for a release or `dev` for a beta. The tables below
describe the setup once the triggers are back on.

A manual Release run has checkboxes:

- **Platforms**, all ticked by default. Untick some for a quick beta. A run from
  `main` needs all four, because a released version cannot be added to later.
- **Build even if the code has not changed**, off by default. Tick it to build
  the platforms an earlier beta of the same code left out; they come out as a
  new beta.

### Branches

| Branch | A push publishes | Example tag |
| --- | --- | --- |
| `main` | A release, marked latest | `v0.2.0` |
| `dev` | A pre-release (beta) | `v0.2.0-beta.57` |
| PR into `main` or `dev` | Nothing: CI only (gofmt, vet, tests) | — |

Work lands in `dev` and is published as betas; merging `dev` into `main`
publishes the release.

The Release workflow first compares the code with the last release
(`scripts/code-changed.sh`). If only docs, the website or issue forms changed, it
stops there: no tests, no build, no new version. `main` is compared with the last
stable release, `dev` with the last release or beta.

### Version

The version lives in one place: the `VERSION` file at the repository root, a
single `x.y.z` line. It is the version of the **next** release.

- A release from `main` is tagged `v<VERSION>`.
- A beta from `dev` is tagged `v<VERSION>-beta.<N>`, where `N` is the run number
  of the Release workflow: it only grows, so betas sort in the order they were
  built.
- Once `v<VERSION>` is released, a further push to `main` or `dev` fails in the
  "Resolve version" step until `VERSION` is bumped. This keeps a released
  version final and stops betas of an already released version.

So, after a release: bump `VERSION` in `dev` first (`0.2.0` → `0.3.0`), then
keep working.

The version reaches the binaries through
`-ldflags -X=rawconv/internal/version.Version=<version>`: the GUI shows it in
the window title, `rawconv-cli -version` prints it. `go run` builds show `dev`,
`make build` builds `<VERSION>-dev`. The macOS bundle and the Windows exe carry
only the numeric `x.y.z` (bundles reject a suffix) plus the run number as the
build number.

### What a release contains

| Archive | Built on | Contents |
| --- | --- | --- |
| `rawconv-<v>-macos-arm64.zip` | `macos-latest` | `ProRes Raw to DNG Converter.app` (ffmpeg in `Contents/Resources`), `cli/` (`rawconv-cli`, `prrinfo`, ffmpeg) |
| `rawconv-<v>-macos-amd64.zip` | `macos-15-intel` | same |
| `rawconv-<v>-windows-amd64.zip` | `windows-latest` (MSYS2 MINGW64) | `ProRes Raw to DNG Converter.exe`, `rawconv-cli.exe`, `prrinfo.exe`, `ffmpeg.exe`, `ffprobe.exe` |
| `rawconv-<v>-linux-amd64.tar.xz` | `ubuntu-22.04` | `rawconv`, `rawconv-cli`, `prrinfo`, `ffmpeg`, `ffprobe` |
| `SHA256SUMS.txt` | | Checksums of the archives |

Fyne needs cgo, so each platform is built on its own runner rather than
cross-compiled. ffmpeg sits where `ffmpeg.Find` looks for it: next to the
executable, or in `../Resources` of the app bundle.

The macOS app is not signed or notarized; the release notes tell users to run
`xattr -dr com.apple.quarantine "ProRes Raw to DNG Converter.app"` once. The
full steps are in [docs/INSTALLATION.md](docs/INSTALLATION.md#macos).

### Bundled ffmpeg

`scripts/build-ffmpeg.sh` builds ffmpeg and ffprobe from the official source
tarball, pinned by version and SHA-256: static, LGPL (no `--enable-gpl`), with
only the decoders, demuxer, muxers and filters the pipeline uses. Each archive
ships `ffmpeg-LICENSE.txt` (LGPL 2.1) and `ffmpeg-SOURCE.txt` (source URL,
checksum, configure flags), as the LGPL requires. `--disable-autodetect` turns
threading off too, so the script enables it per platform (pthreads, Win32
threads on Windows): without it the decoder runs on one core.

Keep it at 9.1 or later: that release fixed the end of a component (above) and made
the inverse DCT exact to about 2 of 65535. `internal/prr/pixels.go` is a port of the
same inverse DCT, so when FFmpeg changes it, port the change and compare the sensels
again.

The binaries are committed, one directory per platform under
`third_party/ffmpeg`, so a release does not build them. Pushing a change to the
script starts the Build ffmpeg workflow (`ffmpeg.yml`), which builds all four and
commits them to the same branch; pull afterwards. `BUILT_FROM` holds the git hash of the script they
were built by, and a release stops if it is not the current one. Every rebuild
adds about 12 MB to the history, so change the script only when needed. When the pipeline starts using a
new codec, muxer or filter, add it to `CONFIGURE_FLAGS` in the script.

### Building an archive locally

```bash
go install fyne.io/tools/cmd/fyne@latest
make dist       # dist/rawconv-<VERSION>-dev-<os>-<arch>.zip / .tar.xz
```

On Windows run these from an MSYS2 MINGW64 shell with `make`, `zip`, `curl`
and `mingw-w64-x86_64-gcc` installed.

### Release files

| File | Role |
| --- | --- |
| `VERSION` | The next release's version |
| `internal/version` | The variable the version is linked into |
| `FyneApp.toml`, `Icon.png` | App name, ID and icon for `fyne package` |
| `scripts/build-ffmpeg.sh` | Builds the bundled ffmpeg |
| `scripts/code-changed.sh` | Tells whether there is anything new to release |
| `scripts/package.sh` | Builds the archive for the current platform |
| `.github/workflows/ci.yml` | gofmt, vet, `go test -race` on PRs and during every release, which is published only if they pass |
| `.github/workflows/ffmpeg.yml` | Builds the bundled ffmpeg for every platform and commits it |
| `.github/actions/setup-go` | Go for the workflows, with a build cache that every successful run renews |
| `.github/workflows/release.yml` | Version, build matrix with tests on every platform, GitHub release |
