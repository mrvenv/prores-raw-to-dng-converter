# Installation

## Download

1. Open the [Releases page](https://github.com/mrvenv/prores-raw-to-dng-converter/releases).
   The newest version is at the top; versions marked *Pre-release* are betas.
2. Under **Assets**, click the archive for your system. If the list is folded,
   click **Assets** to open it.

| System | Archive |
| --- | --- |
| macOS 12 or later, Apple silicon (M1 and newer) | `rawconv-<version>-macos-arm64.zip` |
| macOS 12 or later, Intel | `rawconv-<version>-macos-amd64.zip` |
| Windows 10 or 11, 64-bit | `rawconv-<version>-windows-amd64.zip` |
| Linux, 64-bit | `rawconv-<version>-linux-amd64.tar.xz` |

Ignore the **Source code** files and the green **Code** button: they hold the
program's source, not the app. ffmpeg is already inside the archive, so there is
nothing else to install.

**Which Mac do I have?** Open the Apple menu → **About This Mac**. If it says
*Chip: Apple M…*, take `arm64`; if it says *Processor: Intel*, take `amd64`.

The app is not signed, so macOS and Windows warn you the first time you open
it. The steps below get you past that once.

## macOS

1. Unzip the archive and move **ProRes Raw to DNG Converter.app** to
   **Applications**.
2. Open **Terminal**, paste this line and press Return:

   ```sh
   xattr -dr com.apple.quarantine "/Applications/ProRes Raw to DNG Converter.app"
   ```

3. Open the app as usual.

**Without Terminal:** try to open the app and close the warning. Then go to
**System Settings → Privacy & Security**, scroll down and click **Open Anyway**.
If macOS says the app is damaged, use the Terminal line.

The `cli/` folder holds the [command-line tool](CLI.md). The app does not need
it.

## Windows

1. Unzip the archive into its own folder and keep the files together: the app
   needs the `ffmpeg.exe` and `ffprobe.exe` next to it.
2. Open **ProRes Raw to DNG Converter.exe**. If you see *Windows protected your
   PC*, click **More info → Run anyway**.

## Linux

Unpack the archive, keep the files together and start the app:

```sh
tar -xJf rawconv-<version>-linux-amd64.tar.xz
cd rawconv-<version>-linux-amd64
./rawconv
```

You need a desktop with OpenGL, on X11 or Wayland.

## Check the download (optional)

Compare the archive's checksum with `SHA256SUMS.txt` on the release page:

| System | Command |
| --- | --- |
| macOS | `shasum -a 256 <archive>` |
| Windows (PowerShell) | `Get-FileHash <archive>` |
| Linux | `sha256sum <archive>` |

## Update or uninstall

- **Update:** download the new version and replace the old app or folder. On
  macOS and Windows the first-launch step is needed again.
- **Uninstall:** delete the app or folder. Only a small settings file with your
  output folder, compression and statistics choice stays behind.

**Next:** [convert your first clip](USAGE.md).
