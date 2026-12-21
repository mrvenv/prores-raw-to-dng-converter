# Converting clips

From ProRes RAW clips to CinemaDNG in DaVinci Resolve, or to
[smaller ProRes RAW](#smaller-prores-raw), and [from CinemaDNG to ProRes RAW](#cinemadng-to-prores-raw). If the app is not
installed yet, start with [Installation](INSTALLATION.md).

![The app window during a conversion](images/app.png)

The first time you open it, the app may ask to send anonymous statistics. Nothing is
sent unless you agree; [Privacy](PRIVACY.md) lists what that is.

## Convert

1. **Add clips.** Drop `.mov` or `.mp4` files or whole folders onto the window,
   or use **Clips…** and **Folder…** (Esc closes the file dialog). Subfolders are searched too, so
   you can drop a whole card. Select a clip to see its [preview](#preview);
   **Remove** or the Delete key takes it off the list, and the file stays.
2. **Choose the output folder** under **Save to**. The default is `Movies/CinemaDNG` in your home
   folder.
3. **Choose the format** under **Convert to**. **CinemaDNG** is the default and what the next steps are
   about; the other one is [ProRes RAW](#smaller-prores-raw).
4. **Choose the compression.** **12-bit** is a good default.
   The **Resolve only** modes are smaller but visibly softer;
   [Compression](COMPRESSION.md) explains them all. The list shows the size of
   each clip before and after, and the lines above **Save to** the size of the whole list.
   The app measures it on the first frame of each clip, so it appears after a few seconds.
5. **Keep or skip the audio** with **Extract audio (WAV)**.
6. **Convert only a part**, if you like: pick it on the [timeline](#timeline) or
   choose a [Crop](#crop).
7. **Leave Exposure on Automatic**, unless clips from your camera came out
   too bright or too dark; see [Exposure](#exposure).
8. **Press Convert.** Each clip has its own progress bar in the list; the one at
   the bottom of the window covers the whole list.

If the output disk looks too small for the list, the app asks before it starts.
When the list is finished, you get a system notification; **Open** below the
output folder shows the result.

**Cancel**, in place of **Convert**, stops the conversion and leaves the frames already written on disk.
The app remembers the output folder, format, size and compression for next time, and the
sizes of the window, the list and the log. Drag their edges to change them.

## Smaller ProRes RAW

Choose **ProRes RAW** as the format to keep a clip as ProRes RAW and make
its file smaller, for example a 60 GB HQ clip about 30 GB. Type the **Size of each
clip**, or pick one from the list:

- **a part of the source**, such as `50%`;
- **a size**, such as `30 GB`;
- **`standard`**, the usual bitrate of ProRes RAW that is not HQ;
- **`lossless`**, to copy the frames as they are, for [trimming and cropping](#trim-or-crop-without-loss).

The result is one `.mov` file with the same frame rate, audio, timecode and camera
metadata. White balance and ISO stay adjustable, as in the source, but you need
software that opens ProRes RAW: DaVinci Resolve 20.2 or later, or Final Cut Pro.

The clip loses fine detail and grain, more the smaller it gets, and what is lost cannot be
brought back. Look at [Preview](#preview) first, and keep the source until you have
checked the result. Compression, Exposure and Extract audio do not apply to this format.

## Trim or crop without loss

Long takes and open-gate clips are often archived whole only because cutting them
would compress them again. This does not:

1. Choose **ProRes RAW** and the size **`lossless`**.
2. Set the start and end on the [timeline](#timeline), choose a [Crop](#crop), or both.
3. Press **Convert**.

The frames you keep are copied, so every pixel is the same as in the source. The sound,
timecode and camera metadata are cut to match. CinemaDNG folders cannot be copied this
way: they have no ProRes RAW frames yet.

> [!WARNING]
> This is new. Trimmed and cropped clips have not been checked in DaVinci Resolve or
> Final Cut Pro yet. Open the result there before you delete a source.

## Crop

**Crop** keeps the middle of the picture in the chosen shape, for every clip in the list
and in both formats. The preview dims what is left out.

ProRes RAW stores the picture in tiles, and the crop follows their edges so that nothing
has to be compressed again. In width it moves in steps of a tile, for example 256 pixels
on a Panasonic GH7 and 128 on a Sony with an Atomos recorder, and in height in steps
of 16. So the shape may be slightly off, though GH7 open gate at 5728×3024 gives exactly 16:9
at 5376×3024.

## What to spend the size on

Two options below the settings of both formats change where the detail goes, not how
large the clip gets. Both are off at first and are remembered. An option is grey where it
would change nothing. Compare in the preview, at 100% or closer.

When an option is on, a slider below it sets how strongly it works. 100% is the usual
strength; **Preserve texture** goes up to 200%, which can look rougher than the source.

**Preserve texture (psy-RD)** keeps more grain and fine texture where compression would
smooth it away; the grain is less exact in return. It is for **ProRes RAW**, where the
difference is subtle, and for the **Resolve only** compressions, where it shows most at 12:1
and 16:1. The other compressions do not smooth anything.

**Noise-aware (Poisson-Gauss)** measures the noise of the sensor in the first frame and
spends less on what this noise hides. It does not remove noise. It is for conversions with
CinemaDNG on either side:

- *CinemaDNG to ProRes RAW*: highlights gain the most, and midtones may lose a little.
  It works best on uncompressed, lossless or 12-bit frames, as smaller ones have lost
  part of their noise. ProRes RAW clips in the same list are converted without it.
- *ProRes RAW to CinemaDNG*, with 12-bit or any ratio: the difference is small, and there is
  none on cameras with little noise in the shadows.

With both on, grain that is no stronger than the sensor's noise is not kept: choose only
**Preserve texture** if you want the grain.

The names of such clips end in `-psy`, `-noise` or both, with the strength if it is not 100%
(`-psy150`), so you can keep versions side by side.

## Preview

The middle of the window shows a frame of the selected clip before you convert
anything, the first one until you [move](#timeline). On the left of the line is the original, on the right what the chosen settings
leave of it, with the size of one frame. *Limited by noise* means the clip cannot
reach the chosen ratio without banding, so two modes may give the
[same size](COMPRESSION.md#how-the-modes-differ).

![The preview at 200%: the original left of the line, Resolve only 16:1 right of it](images/preview.png)

- **Drag the line** to compare the two sides.
- **Zoom to 100% or 200%** to judge detail and grain. To zoom freely, pinch on a Mac's
  trackpad, or scroll while you hold Shift, Ctrl or Cmd.
- **Drag or scroll** the zoomed picture to move around.
- **Change the settings** on the right, and the preview follows.
- **Use the arrow keys** in the list to go from clip to clip.

Bright areas such as the sky keep their detail here; what is pure white is blown
out in the clip itself.

The Resolve only modes take a few seconds to calculate. Colours are close to the
result but not a match for DaVinci Resolve, which treats some cameras its own way.
A GH7 clip, for example, opens there flat and grey. So check a camera new to you
in Resolve on one short clip.

## Timeline

The bar below the preview is the length of the clip.

- **Click or drag the upper half** to move through the clip.
- **Play** shows it at its own speed, in lower detail and without sound; frames are skipped
  if the computer cannot keep up. When you pause, the full frame and the comparison return.
- **Drag the handles in the lower half**, or use **Set start** and **Set end**, to choose the
  part to convert. The start and end you see are both kept. Each clip has its own part, and
  the list shows how many frames it has. **Whole clip** undoes it.

| Key | |
| --- | --- |
| Space | Play or pause |
| ← → | One frame back or forward |
| I, O | Set the start or the end to this frame |

The parts are not remembered when you close the app, and cannot be changed during a
conversion. The ratio compressions of CinemaDNG are set by the first frame you keep, so
the sizes and the comparison, which go by the first frame of the clip, may differ a little.

## Exposure

On **Automatic** the app uses the exposure stored in the clip and recognises the
camera: some models need a fixed correction to look right in Resolve, and the app
adds it. Cameras it does not know get the standard setting.

If clips open too bright or too dark, choose a correction in the **Exposure** menu
and convert again. It is added to the automatic exposure, in stops: +1 is twice as
bright. [Preview](#preview) shows the change at once.

The raw data stays the same; only the brightness the clip opens with changes, so
you can still adjust it in Resolve.

The correction applies to every clip in the list, so convert clips that need
different ones separately. The menu returns to Automatic when you restart the app.

## CinemaDNG to ProRes RAW

> [!WARNING]
> This is experimental: the result has not been checked in DaVinci Resolve or Final Cut
> Pro yet. Keep the DNG frames.

Drop the folder that holds the `.dng` frames of a clip, or a folder with many such
folders. Each one is a single clip in the list. The format changes to **ProRes RAW**,
the only one such a clip can be converted to, and the
[size of each clip](#smaller-prores-raw) is a part of the size of the frames.

The movie gets the frame rate and timecode of the frames and the sound of a WAV file in
the same folder. Frames made by this app work; raw frames written by a camera or
another program may be refused.

## What you get

Each clip gets its own folder. `A001_C003.mov` converted with 12-bit
becomes:

```
Movies/CinemaDNG/
└── A001_C003_12bit/
    ├── A001_C003_12bit_000000.dng    one file per frame
    ├── A001_C003_12bit_000001.dng
    ├── …
    ├── A001_C003_12bit.wav           audio
    └── metadata.json                 tags from the source clip
```

A smaller ProRes RAW clip gets a folder too, with one file and its metadata:

```
A001_C003_prores-raw-50pct/
├── A001_C003_prores-raw-50pct.mov
└── metadata.json
```

The name of a part of a clip ends in its first and last frame, counted from 0, and that of
a cropped one in the shape: `A001_C003_prores-raw-lossless_f100-349_crop16to9`.

`metadata.json` tells the app the clip is finished; you do not need it to edit. Keep it
next to the DNG frames if you may convert them to ProRes RAW later: the camera's name and
settings, such as V-Log, come from it. Without them, DaVinci Resolve may pick the wrong gamma for
the clip; choose the right one in the **Camera RAW** settings then.

## Convert again

**Convert** skips clips that are already finished with the same settings, so after
**Cancel** or a crash just press it again. A clip that stopped halfway starts over.

- **Another format, size, compression, part or crop** makes a new folder, so you can compare versions side
  by side.
- **Another exposure, audio setting or app version** converts the clip again and
  overwrites the frames in the existing folder.
- **To redo a finished clip**, delete its folder.

## Opening in DaVinci Resolve

1. In the **Media** page, go to the output folder and open the clip's folder.
   Resolve shows the frames as one clip.
2. Add it to the media pool.
3. Leave its Camera Raw settings at **As shot**. On a
   [checked camera](https://github.com/mrvenv/prores-raw-to-dng-converter#cameras), the exposure is then right.

**Flat and grey?** Resolve recognises some cameras, such as the Panasonic GH7,
and shows their clips as a log image. Nothing is lost: convert it to Rec.709 as
you do with other log footage. The clip's Camera Raw settings show the gamma
Resolve uses.

**Too bright or too dark?** This can happen with cameras that are not checked
yet. Convert again with the app's [Exposure](#exposure) menu, or set **Decode
Using** to **Clip** in the Camera Raw settings and adjust **Exposure**. Please also
[tell us](https://github.com/mrvenv/prores-raw-to-dng-converter/issues) which
camera it was.

## Troubleshooting

| What you see | What to do |
| --- | --- |
| Frames are black in Finder, Preview or a photo app | Expected with the **Resolve only** modes. For other software, convert with **12-bit**. |
| GH7 frames are much darker in Finder or a photo app than in the app's Preview | Expected: the frames are set for Resolve, which brightens GH7 clips by about 4 stops. Judge exposure in Resolve. |
| Resolve still shows old frames after you converted again | Remove the clip from the media pool and import it again. |
| Conversion is slow | Raw video is heavy: expect about 3–5 frames per second at 5.7K on a 2019 Intel laptop. Test settings on a short clip first. |

### Messages in the app

| Message | Meaning |
| --- | --- |
| `⚠ ffmpeg with ProRes RAW support (8.0+) not found` | The app cannot find the ffmpeg it came with. Keep its files together or install it again. |
| `warning: 8:1 would posterise this clip; stopping at its noise floor, about 5.2:1` | The app stopped at a lower ratio to avoid banding. The **Resolve only** modes go smaller, with softer detail. |
| `warning: the clip has no white balance; using auto white balance` | White balance was estimated from the first frame. Check **Color Temp** and **Tint** in Resolve. |
| `warning: the clip has no exposure gain; using auto exposure` | Exposure was estimated from the first frame. Check **Exposure** in Resolve. |
| `<clip>: already converted with these settings, skipped` | See [Convert again](#convert-again). |
| `warning: the output disk has only … free` | The clip may not fit. Free some space or choose a smaller compression. |
| `warning: … frames are larger than … allows` | ProRes RAW cannot get this small on this clip. The file is as small as possible. |
| `warning: the clip is converted without the noise model` | **Noise-aware** is on, but this is a ProRes RAW clip converted to ProRes RAW, or its first frame is too bright or too small to measure. |
| `warning: the clip is not larger than … already` | The clip is copied without loss. |
| `ERROR <clip>: …` | This clip failed; the others still convert. Often the clip is not ProRes RAW, or the disk is full. |
| `a CinemaDNG clip has no ProRes RAW frames to copy` | The size is `lossless`, which is only for ProRes RAW clips. Choose another size. |
| `choose ProRes RAW to convert it` | The clip is [a CinemaDNG folder](#cinemadng-to-prores-raw) and the format is CinemaDNG. |
| `skip <path>: …` | This file or folder could not be read. |

Still stuck? [Open an issue](https://github.com/mrvenv/prores-raw-to-dng-converter/issues)
and paste the log from the bottom of the window.
