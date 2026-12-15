# Compression

**Not sure? Keep JPEG 12-bit.** It looks like the original and is standard
CinemaDNG. If you only work in DaVinci Resolve and want much smaller files, use
**Resolve only: DCT 8:1**.

## All modes

| In the app | On the command line | Opens in | Quality | 5.7K frame |
| --- | --- | --- | --- | --- |
| Uncompressed (16-bit) | `none` | Any DNG software | Exact copy | 35 MB |
| Lossless JPEG (16-bit) | `lossless` | Any DNG software | Exact copy | 19 MB |
| **JPEG 12-bit** (default) | `12bit` | Any DNG software | Visually lossless | 14.5 MB |
| JPEG 3:1 | `3:1` | Any DNG software | Smooth areas may show banding | 8.7 MB |
| JPEG 5:1 | `5:1` | Any DNG software | More risk of banding | 5.2 MB |
| JPEG 8:1 | `8:1` | Any DNG software | Often stops before 8:1, see below | 5.0 MB |
| Resolve only: DCT 3:1 | `resolve-3:1` | **Resolve only** | Slightly softer grain | 8.6 MB |
| Resolve only: DCT 5:1 | `resolve-5:1` | **Resolve only** | Softer grain | 5.2 MB |
| Resolve only: DCT 8:1 | `resolve-8:1` | **Resolve only** | Softer fine detail | 3.2 MB |
| Resolve only: DCT 12:1 | `resolve-12:1` | **Resolve only** | Noticeably softer detail | 2.2 MB |
| Resolve only: DCT 16:1 | `resolve-16:1` | **Resolve only** | Softest detail; colour still holds | 1.6 MB |

Sizes were measured on one Panasonic GH7 clip (5728×3024, ISO 500). They grow
with resolution, and noisy footage makes the lossless and 12-bit files larger.

## How the modes differ

**JPEG 3:1, 5:1 and 8:1** store fewer brightness steps. Too few steps cause
banding and colour blotches in smooth areas, so the app stops at the clip's
noise level even if it has not reached the ratio. The log tells you when that
happens: the GH7 clip above stopped at 5.2:1 instead of 8:1.

**Resolve only (DCT)** compresses more like a photo JPEG, but on the raw sensor
data. It gives up fine detail and grain first, and avoids banding.

> **Only DaVinci Resolve opens these files.** The DNG standard does not allow this kind of compression for raw sensor data.
> DaVinci Resolve reads it anyway. Other software, including macOS Preview,
> Lightroom and Photoshop, shows black frames. Keep the source clip.

## What the ratios mean

Ratios compare the result with uncompressed 12-bit raw, as camera makers do. A
ProRes RAW clip is already at about 3:1 to 4:1 on that scale, so every mode with
a ratio in its name loses some quality against the source.

The setting is chosen on the first frame and used for the whole clip, so quality
does not flicker.
