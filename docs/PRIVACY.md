# Privacy

Your clips never leave your computer: they are converted there, without an
account.

## Statistics from the app

The app can send anonymous statistics after each conversion. They show which
cameras people use and where conversions fail, so the right cameras get support
next.

**Nothing is sent unless you agree.** The app asks the first time you open it.
You can change your answer at any time in the **Statistics** menu.

| Sent | Example |
| --- | --- |
| Camera model | `Panasonic DC-GH7` |
| External recorder and its software version | `Atomos ShogunInferno 9.0` |
| Resolution and frame rate | `5728x3024`, `23.976` |
| Clip length, as a range | `10-60 s` |
| Compression mode, or `prores-raw` and how its size was set, without the number | `12bit`, `prores-raw ratio` |
| Your exposure correction, in stops | `-1` |
| Whether it worked, or the kind of error | `done`, `error: disk full` |
| Conversion speed, in frames per second | `4.2` |
| System and processor | `darwin/arm64` |
| App version | `0.1.0` |

**Never sent:** footage, file and folder names, shooting dates, serial numbers,
a name you gave your camera, or the text of error messages.

As with any internet connection, the server sees your IP address. The statistics
tool, [Umami](https://umami.is), uses it to work out an approximate location
(country, region and city) and to tell visitors apart.

The [command-line tool](CLI.md) sends nothing.

## This website

The website counts visits with the same tool, without cookies.

## Questions

[Open an issue](https://github.com/mrvenv/prores-raw-to-dng-converter/issues).
Issues are public. The code that sends the statistics is
[public too](https://github.com/mrvenv/prores-raw-to-dng-converter/tree/main/internal/telemetry).
