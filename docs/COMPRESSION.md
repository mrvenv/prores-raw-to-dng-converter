# Compression

**Not sure? Keep 12-bit.** It looks like the original and is standard
CinemaDNG.

**Resolve only modes look visibly softer.** In Resolve, the difference from the
ordinary modes can be easy to see in fine detail and grain. Use them when small
files matter more than detail, and compare them on your own clip first in the
app's [Preview](USAGE.md#preview).

This page is about CinemaDNG. To keep a clip as ProRes RAW, see
[Smaller ProRes RAW](USAGE.md#smaller-prores-raw).

## All modes

| In the app | On the command line | Opens in | Quality | 5.7K frame |
| --- | --- | --- | --- | --- |
| Uncompressed (16-bit) | `none` | Any DNG software | Exact copy | 35 MB |
| Lossless (exact copy) | `lossless` | Any DNG software | Exact copy | 19 MB |
| **12-bit (visually lossless)**, the default | `12bit` | Any DNG software | Visually lossless | 14.5 MB |
| 3:1 (sharp, slight banding risk) | `3:1` | Any DNG software | Smooth areas may show banding | 8.7 MB |
| Up to 5:1 (sharp, may show banding) | `5:1` | Any DNG software | More risk of banding | 5.2 MB |
| Up to 8:1 (sharp, may show banding) | `8:1` | Any DNG software | Often stops before 8:1, see below | 5.0 MB |
| Resolve only 3:1 (softer grain) | `resolve-3:1` | **Resolve only** | Slightly softer grain | 8.6 MB |
| Resolve only 5:1 (softer grain) | `resolve-5:1` | **Resolve only** | Softer grain | 5.2 MB |
| Resolve only 8:1 (soft detail) | `resolve-8:1` | **Resolve only** | Softer fine detail | 3.2 MB |
| Resolve only 12:1 (very soft detail) | `resolve-12:1` | **Resolve only** | Noticeably softer detail | 2.2 MB |
| Resolve only 16:1 (softest, smallest) | `resolve-16:1` | **Resolve only** | Softest detail; colour still holds | 1.6 MB |

Sizes were measured on one Panasonic GH7 clip (5728×3024, ISO 500). They grow
with resolution, and noisy footage makes the lossless and 12-bit files larger.

## How the modes differ

**3:1, 5:1 and 8:1** keep detail sharp but store fewer brightness steps. Too few steps cause
banding and colour blotches in smooth areas, so the app stops at the clip's
noise level even if it has not reached the ratio. Preview then says
*limited by noise*: the GH7 clip above stopped at 5.2:1 instead of 8:1. On a noisier
clip 5:1 and 8:1 can give exactly the same files.

**Resolve only** compresses more like a photo JPEG, but on the raw sensor
data. It gives up fine detail and grain first, and avoids banding.

**The same ratio does not mean the same size.** On that clip, Resolve only 8:1 is
3.2 MB a frame and the ordinary 8:1 is 5.0 MB, so Resolve only also loses more.
For a fair comparison, pick modes with a similar frame size in the table.

> **Only DaVinci Resolve opens these files.** The DNG standard does not allow this kind of compression for raw sensor data.
> DaVinci Resolve reads it anyway. Other software, including macOS Preview,
> Lightroom and Photoshop, shows black frames. Keep the source clip.

## What the ratios mean

Ratios compare the result with uncompressed 12-bit raw, as camera makers do. A
ProRes RAW clip is already at about 3:1 to 4:1 on that scale, so every mode with
a ratio in its name loses some quality against the source.

The setting is chosen on the first frame and used for the whole clip, so quality
does not flicker.
