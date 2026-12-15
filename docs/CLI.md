# Command line

`rawconv-cli` converts clips from a terminal or a script, with the same results
as the app.

```sh
rawconv-cli [flags] clip.mov [clip2.mov ...]
```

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

# Try a setting on the first 48 frames, without audio
rawconv-cli -frames 48 -audio=false -o test clip.mov
```

## Flags

Flags go before the clips.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-o <folder>` | current folder | Output folder |
| `-compression <mode>` | `12bit` | `none`, `lossless`, `12bit`, `3:1`, `5:1`, `8:1`, `resolve-3:1`, `resolve-5:1`, `resolve-8:1`, `resolve-12:1` or `resolve-16:1`; see [Compression](COMPRESSION.md) |
| `-exposure <stops>` | `0` | Make clips from cameras the tool does not recognise brighter (`1.5`) or darker (`-1`), from -5 to 5 stops; see [Exposure](USAGE.md#exposure) |
| `-frames <n>` | all | Convert only the first `n` frames |
| `-force` | off | Convert again even if the clip is already converted with the same settings; without it such clips are [skipped](USAGE.md#convert-again) |
| `-audio=false` | audio on | Do not save the audio |
| `-j <n>` | automatic | How many frames to write in parallel |
| `-version` | | Print the version and exit |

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
| `2` | Wrong usage: unknown flag or compression, or no clips given |
