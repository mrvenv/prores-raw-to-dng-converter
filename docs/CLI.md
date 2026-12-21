# Command line

`rawconv-cli` converts clips from a terminal or a script, with the same results
as the app.

```sh
rawconv-cli [flags] clip.mov [clip2.mov ...]
```

Instead of a movie, a clip can be a folder of CinemaDNG frames; use it with
`-format prores-raw` ([experimental](USAGE.md#cinemadng-to-prores-raw)).

It comes with every [release](https://github.com/mrvenv/prores-raw-to-dng-converter/releases):
in the `cli/` folder on macOS, next to the app on Windows and Linux. Run it from
that folder, for example as `./rawconv-cli`, and keep `ffmpeg` and `ffprobe`
next to it.

On macOS, allow the unsigned tools once, from the unzipped folder:

```sh
xattr -dr com.apple.quarantine cli
```

## Examples

```sh
# Default settings: 12-bit, all frames, with audio
rawconv-cli -o ~/Movies/CinemaDNG clip.mov

# Every clip in a folder, as small files for Resolve
rawconv-cli -compression resolve-8:1 -o out /Volumes/CARD/*.mov

# The same clip as ProRes RAW, half the size
rawconv-cli -format prores-raw -target-ratio 0.5 -o out clip.mov

# CinemaDNG frames as ProRes RAW (experimental)
rawconv-cli -format prores-raw -target-ratio 0.9 -o out A001_C003_8to1/

# Cut 250 frames out of a clip and crop it to 16:9 without any loss
rawconv-cli -format prores-raw -profile lossless -first 100 -frames 250 -crop 16:9 -o out clip.mov

# Try a setting on the first 48 frames, without audio
rawconv-cli -frames 48 -audio=false -o test clip.mov
```

## Flags

Flags go before the clips.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-o <folder>` | current folder | Output folder |
| `-format <format>` | `dng` | `dng` for CinemaDNG, `prores-raw` for [ProRes RAW](USAGE.md#smaller-prores-raw) |
| `-compression <mode>` | `12bit` | `none`, `lossless`, `12bit`, `3:1`, `5:1`, `8:1`, `resolve-3:1`, `resolve-5:1`, `resolve-8:1`, `resolve-12:1` or `resolve-16:1`; see [Compression](COMPRESSION.md) |
| `-exposure <stops>` | `0` | Make clips brighter (`1.5`) or darker (`-1`) than the automatic exposure, from -5 to 5 stops; see [Exposure](USAGE.md#exposure) |
| `-first <n>` | `0` | Leave out the first `n` frames |
| `-frames <n>` | all | Convert only `n` frames, counted after `-first` |
| `-crop <part>` | whole picture | An aspect ratio such as `16:9`, around the middle, or `<width>x<height>+<left>+<top>` in pixels; see [Crop](USAGE.md#crop) |
| `-force` | off | Convert again even if the clip is already converted with the same settings; without it such clips are [skipped](USAGE.md#convert-again) |
| `-audio=false` | audio on | Do not save the audio |
| `-j <n>` | automatic | How much to work on in parallel: frames for `dng`, parts of frames for `prores-raw` |
| `-version` | | Print the version and exit |

`-compression`, `-exposure` and `-audio` are for `dng` only.

An aspect ratio is cut as closely as the clip's own grid allows. A rectangle has to
follow the grid exactly; if it does not, the error names the nearest one that does.

### ProRes RAW size

With `-format prores-raw`, give at most one of these. Without any, each clip becomes
half its size.

| Flag | Meaning |
| --- | --- |
| `-target-ratio <part>` | Size of each clip as a part of the source, over 0 and up to 1: `0.5` is half |
| `-target-size <size>` | Size of each clip: `30G`, `800M`; decimal units, as drive makers count |
| `-profile standard` | The usual bitrate of ProRes RAW that is not HQ |
| `-profile lossless` | The frames are copied, not compressed again. For [trimming and cropping](USAGE.md#trim-or-crop-without-loss); not for CinemaDNG folders or with tuning |

### Tuning

These change where the detail goes, not how large the clip gets; see
[What to spend the size on](USAGE.md#what-to-spend-the-size-on).

Each takes a strength in percent, `100` being the usual one: `-psy-rd 150`.

| Flag | Meaning | Works with |
| --- | --- | --- |
| `-psy-rd <0-200>` | Keep more texture and grain | `prores-raw`; `dng` with a `resolve-*` compression |
| `-noise-aware <0-100>` | Spend less on what the sensor's noise hides | `prores-raw` from CinemaDNG; `dng` with `12bit` or any ratio |

### Testing

`-passthrough-test` writes nothing. It takes every frame of the clips apart, puts it
together again and checks that no value changed. Run it on a clip from a camera that
is new to you before you trust the ProRes RAW output, and
[report](https://github.com/mrvenv/prores-raw-to-dng-converter/issues) a failure.

## Output

Files are laid out [as in the app](USAGE.md#what-you-get). In folder and file
names a ratio's `:` becomes `to`, so `resolve-8:1` writes
`clip_resolve-8to1/clip_resolve-8to1_000000.dng`.

While it works, the tool shows frames done, speed, time so far and time left:

```
120 / 450 · 6.1 fps · 0:20, ~0:54 left
```

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Every clip was converted or already done |
| `1` | At least one clip failed (the others were still converted), or ffmpeg was not found |
| `2` | Wrong usage: an unknown flag or value, flags that do not go together, or no clips given |
