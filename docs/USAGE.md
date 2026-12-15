# Converting clips

From ProRes RAW clips to CinemaDNG in DaVinci Resolve. If the app is not
installed yet, start with [Installation](INSTALLATION.md).

![The app window during a conversion](images/app.png)

## Convert

1. **Add clips.** Drop `.mov` or `.mp4` files or whole folders onto the window,
   or use **Add clips…** and **Add folder…**. Subfolders are searched too, so
   you can drop a whole card.
2. **Choose the output folder.** The default is `Movies/CinemaDNG` in your home
   folder.
3. **Choose the compression.** **JPEG 12-bit** is a good default.
   [Compression](COMPRESSION.md) explains the others. The line below the menu
   estimates how much space the whole list will take.
4. **Keep or skip the audio** with **Extract audio (WAV)**.
5. **Press Convert.** Each clip has its own progress bar; the one below the
   estimate covers the whole list.

**Cancel** stops the conversion and leaves the frames already written on disk.
The app remembers the output folder and compression for next time.

## What you get

Each clip gets its own folder. `A001_C003.mov` converted with JPEG 12-bit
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

`metadata.json` is for reference; you do not need it to edit.

## Convert again

**Convert** always converts the whole list, finished clips included.

- **Another compression** makes a new folder, so you can compare versions side
  by side.
- **The same compression** overwrites the frames in the existing folder.

## Opening in DaVinci Resolve

1. In the **Media** page, go to the output folder and open the clip's folder.
   Resolve shows the frames as one clip.
2. Add it to the media pool.
3. Leave its Camera Raw settings at **As shot**. On a
   [checked camera](../README.md#cameras), it matches the ProRes RAW source.

**Too bright or too dark?** This can happen with cameras that are not checked
yet. In the Camera Raw settings, set **Decode Using** to **Clip** and adjust
**Exposure**. Please also
[tell us](https://github.com/mrvenv/prores-raw-to-dng-converter/issues) which
camera it was.

## Troubleshooting

| What you see | What to do |
| --- | --- |
| Frames are black in Finder, Preview or a photo app | Expected with the **Resolve only** modes. For other software, convert with **JPEG 12-bit**. |
| Frames are darker or brighter in Finder or Preview than in Resolve | Judge exposure in Resolve: macOS previews ignore the clip's exposure setting. |
| Resolve still shows old frames after you converted again | Remove the clip from the media pool and import it again. |
| Conversion is slow | Raw video is heavy: expect about 3–5 frames per second at 5.7K on a 2019 Intel laptop. Test settings on a short clip first. |

### Messages in the app

| Message | Meaning |
| --- | --- |
| `⚠ ffmpeg with ProRes RAW support (8.0+) not found` | The app cannot find the ffmpeg it came with. Keep its files together or install it again. |
| `warning: 8:1 would posterise this clip; stopping at its noise floor, about 5.2:1` | The app stopped at a lower ratio to avoid banding. For smaller files, use a **Resolve only** mode. |
| `warning: the clip has no white balance; using auto white balance` | White balance was estimated from the first frame. Check **Color Temp** and **Tint** in Resolve. |
| `warning: the clip has no exposure gain; using auto exposure` | Exposure was estimated from the first frame. Check **Exposure** in Resolve. |
| `ERROR <clip>: …` | This clip failed; the others still convert. Often the clip is not ProRes RAW, or the disk is full. |
| `skip <path>: …` | This file or folder could not be read. |

Still stuck? [Open an issue](https://github.com/mrvenv/prores-raw-to-dng-converter/issues)
and paste the log from the bottom of the window.
