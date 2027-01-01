# Phase 3 results: convert and share

Measured on 20 December 2026 on the same laptop as [phase 0](phase-0.md) (Intel i5-8350U, 4 cores, 2017), running
Windows 11, and in a Linux container on it.

The goal was "a 4K clip goes from your folder to a working Discord link without leaving the app". A 400 MB 4K clip becomes
a link, with the tags Discord reads and a video that plays, in about a minute. The link has not been posted in Discord
itself yet.

## What is there now

- **Convert:** make a video fit a size, or choose MP4 (H.264, HEVC, AV1) or GIF. Photos become JPEG, PNG or WebP. The
  result is always a new file.
- **Graphics card encoding**, found when Storedit starts. If the card fails on a video, the processor makes it.
- **Queue:** progress, pause, cancel one or all. It goes on after a restart.
- **Rules:** make a smaller copy of every file over a size, and put it in an album if you like.
- **Share links** for files and albums, with a title, password, end date and Discord preview, and a list of all links.
- **Right-click menu** on pictures, for one file or the whole selection.
- **Renaming** by double click in the details, from the menu, or with `F2`.
- **Docker Compose setup:** one container with the app, ffmpeg and graphics drivers.

## Speed

| Measure | Result |
| --- | --- |
| Link copy of the 4K video (400 MB, 48 s) at 1080p, Intel graphics | 42 s |
| The same in the container, processor only, with another build running | 64 s |
| Shrinking a 12 megapixel photo to 2000 pixels, the resize step | 0.12 s, was 1 s before it used every core |
| First paint with 50,000 files | 0.15 to 0.17 s cached, 0.29 to 0.35 s uncached |
| Scrolling 50,000 files | 60 frames a second, 2 late the first time, then 1 |
| Memory with 50,000 files, Windows | 97 MB |
| Memory of the container after starting, 51 files | 17 MB |
| Stopping the container while it converts | 1.1 s |
| Interface, compressed | 99 KB of script and 9 KB of styles, as in phase 2; the menu adds 11 KB when first used |

## Size of the image

| Choice | Compressed |
| --- | --- |
| Everything: studio, AMD and Intel drivers | 196 MB (508 MB on disk) |
| Without the studio | 162 MB (427 MB on disk) |
| Without the studio, AMD driver only | 149 MB (383 MB on disk) |
| Without the studio or graphics drivers | 65 MB |

The first build with the studio took 8 minutes while tests were running, and was seen using 5.4 GB of memory. Without the
studio it took 2.5 minutes.

## How it works

- The link copy of a video is H.264 up to 1080p, kept apart from the library and removed when no link needs it.
- A visitor's page is made by the server, so Discord finds its tags without running a script.
- Pictures in a link are drawn again, without the camera's details or the place. The original is only there if you allow it.
- A locked link shows no title or picture until the password is right.
- The container starts as root only to give the data folder to your user and join the group that owns the graphics card.
  It then gives up root for good.
- New names for files in the media folder are kept in the database. The folder is never written to.

## What was checked

- **In the container:** signing up, sharing the 4K clip, the Discord tags, playing from the middle, the studio page,
  read-only media, running as an ordinary user, the health check, and going on with a conversion after a stop.
- **In a desktop browser, also at phone size:** the menu, renaming, converting, rules, the queue, links with passwords, and
  the pages visitors see. The main screens were looked at in dark and light.
- **A killed server** kept its queue and started the interrupted conversion again.
- **Older databases:** copies from phases 0, 1 and 2 were brought up to date with nothing lost, the one with 50,000 files
  in 2.3 s.
- The files in the test media folder have the same fingerprints (SHA-256) as before.
- The server, thumbnail, video and web tests pass on Windows, with Intel graphics encoding H.264 and HEVC. The server,
  thumbnail and video tests pass on Linux inside the image, except the graphics card test, which needs a card.

## Open

- **Encoding on an AMD card is not tested**, as there was none to test with. The driver is in the image, and Storedit uses the
  processor if the card does not work. NVIDIA and AMD on Windows are not tested either.
- **`docker compose up` was not run.** The file was read and accepted by Compose, and the image was tested with `docker run`.
- Not tried in Discord itself, or on a real phone, Firefox or Safari.
- NVIDIA cards cannot be used in the container.
- After a crash on Windows, the ffmpeg at work goes on until it is done. Its file is not used.
