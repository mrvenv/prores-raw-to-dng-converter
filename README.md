<div align="center">

<img src="Icon.png" width="112" alt="">

# ProRes Raw to DNG Converter

**Open Apple ProRes RAW in DaVinci Resolve, as CinemaDNG.**<br>
Free and open source, for macOS, Windows and Linux.

[![Release](https://img.shields.io/github/v/release/mrvenv/prores-raw-to-dng-converter?include_prereleases&label=release)](https://github.com/mrvenv/prores-raw-to-dng-converter/releases)
[![License: GPL v3](https://img.shields.io/badge/license-GPLv3-blue)](LICENSE)

[**Download**](#download) ·
[Install](docs/INSTALLATION.md) ·
[Use](docs/USAGE.md) ·
[Compression](docs/COMPRESSION.md) ·
[Command line](docs/CLI.md) ·
[Privacy](docs/PRIVACY.md)

<img src="docs/images/app.png" width="720" alt="The app converting two clips: a progress bar for each clip, the output folder, the compression menu and the log">

</div>

Drop in your ProRes RAW clips and get CinemaDNG sequences that stay raw:
white balance, exposure and colour come from the clip and remain adjustable in
Resolve's Camera Raw panel.

## Features

- **Drag, drop, convert.** Drop single clips or a whole card. ffmpeg is
  included, so there is nothing else to install.
- **You choose the size.** From a bit-exact copy to about 16:1. The default
  opens in any software that reads CinemaDNG.
- **Or stay in ProRes RAW.** [Make a clip smaller](docs/USAGE.md#smaller-prores-raw),
  for example half its size, and keep its audio, timecode and metadata.
- **Trim and crop without loss.** [Cut a ProRes RAW clip](docs/USAGE.md#trim-or-crop-without-loss)
  to the part you need, or open gate to 16:9, without compressing it again.
- **And back again.** Turn CinemaDNG folders
  [into ProRes RAW](docs/USAGE.md#cinemadng-to-prores-raw) (experimental).
- **Colour from the clip.** No camera profiles to find or install.
- **Nothing lost on the way.** Timecode, frame rate, audio, camera, ISO and
  aperture are kept when the clip has them, and the source's own tags are saved
  in `metadata.json`.
- **See it before you convert.** Preview compares the original frame with any
  compression, up to 200%.
- **Pick up where you left off.** Finished clips are skipped, and the app warns
  when the disk is too small.
- **Right exposure, with a manual override.** Checked cameras are set
  automatically, and you can make any clip brighter or darker.
- **Scriptable.** `rawconv-cli` does the same job from a terminal.

## Download

Open the **[Releases page](https://github.com/mrvenv/prores-raw-to-dng-converter/releases)**,
find the newest version at the top and, under **Assets**, click the file for your
system:

| Your computer | File ending in |
| --- | --- |
| Mac with Apple silicon (M1 or newer) | `macos-arm64.zip` |
| Mac with an Intel processor | `macos-amd64.zip` |
| Windows 10 or 11 | `windows-amd64.zip` |
| Linux | `linux-amd64.tar.xz` |

Not the green **Code** button or the **Source code** files: those hold the
program's source, not the app.

## Quick start

1. **Install.** Unzip the file. The app is not signed, so the first launch takes
   one extra step on [macOS](docs/INSTALLATION.md#macos) and
   [Windows](docs/INSTALLATION.md#windows).
2. **Convert.** Drop clips onto the window, choose an output folder and press
   **Convert**.
3. **Open in Resolve.** In the Media page, go to the output folder and add the
   clip to your media pool.

## Which compression?

| You want | Choose | 5.7K frame |
| --- | --- | --- |
| A good default that opens everywhere | **12-bit** | 14.5 MB |
| An exact copy of the sensor data | **Lossless** | 19 MB |
| Small files for Resolve, with softer detail | **Resolve only 8:1**; try it on your clip first | 3.2 MB |

> [!WARNING]
> Frames from the **Resolve only** modes look black in other software. Keep the
> source clip if you may need it elsewhere.

All modes are compared in [Compression](docs/COMPRESSION.md).

## Cameras

Cameras write exposure and colour into ProRes RAW in different ways, so each
model has to be checked on real clips.

| Status | Cameras | What to expect |
| --- | --- | --- |
| ✅ Checked | Panasonic LUMIX GH7 (internal recording) | Right exposure in Resolve. Opens as a [flat log image](docs/USAGE.md#opening-in-davinci-resolve), ready to grade |
| ✅ Checked | Sony A7S III (Atomos Ninja V) | Right exposure in Resolve |
| 🟡 Not checked yet | All others, including those below | Should convert, but may open too bright or too dark; [adjust Exposure in Resolve](docs/USAGE.md#opening-in-davinci-resolve) |

<details>
<summary><b>Cameras that record ProRes RAW but are not checked yet</b></summary>

| Brand | Models |
| --- | --- |
| Canon | EOS R5, R5 C, R6 Mark II |
| DJI | Zenmuse X7, Ronin 4D 6K, Ronin 4D 8K, Inspire 3 |
| FUJIFILM | GFX100, GFX100S, GFX100 II, X-H2, X-H2S, X-S20, X-M5 |
| Nikon | Z6, Z6 II, Z6 III, Z7, Z7 II, Z8, Z9 |
| Olympus / OM System | E-M1 Mark III, E-M1X, OM-1 |
| Panasonic LUMIX | GH5S, GH6, G9 II, S1, S1H, S1R II, S5, S5 II, S5 IIX, BS1H |
| SIGMA | fp, fp L |
| Sony | A1, A1 II, A7R V, A7CR, A9 III, FX3, FX6, FX30 |
| Z CAM | E2, E2C, E2-M4, E2-S6, E2-S6G, E2-F6, E2-F8 |

</details>

### Sample clips wanted

I do not own all of these cameras, so I need your clips to support them. If you
shoot ProRes RAW on a camera that is not checked yet, please
[open a camera report](https://github.com/mrvenv/prores-raw-to-dng-converter/issues/new/choose)
with a link to a sample:

- one or two seconds is enough, straight from the camera or recorder, not
  re-exported;
- an ordinary, normally exposed scene works best;
- issues are public, so only share footage anyone may see.

No clip to share? A note on how the result looks in Resolve helps too.

## Contributing

Bug reports, test clips and code are welcome. [CONTRIBUTING.md](CONTRIBUTING.md)
covers building from source and how the converter works inside.

If the app saves you time, you can
[buy me a coffee](https://buymeacoffee.com/tsofindavid).

## License

Copyright © 2026 tsofindavid. Released under the
[GNU General Public License v3.0](LICENSE): use, change and share it freely. If
you distribute a version of it, modified or not, its source code must be
available under the same license.

The code that reads and writes ProRes RAW frames is based on FFmpeg's decoder by Paul B
Mahol and Lynne (LGPL 2.1 or later).

Release archives include FFmpeg as separate programs under the LGPL 2.1. The
app is built with [Fyne](https://fyne.io) (BSD 3-Clause).
