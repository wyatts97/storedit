<div align="center">

<img src="web/public/favicon.svg" width="112" height="112" alt="Storedit icon">

# Storedit

**Self-hosted photo and video library with editing built in.**

Store your photos and videos, edit them, convert them, share them, and make videos and designs from them, all on your
own server. One small container, with no separate database or machine learning service.

![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-149ECA?logo=react&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-003B57?logo=sqlite&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-one%20container-2496ED?logo=docker&logoColor=white)
[![Licence: AGPL-3.0](https://img.shields.io/badge/licence-AGPL--3.0-d97757)](LICENSE)

[Quick start](#quick-start) · [Features](#features) · [Compared](#compared-with-immich) ·
[Tech stack](#tech-stack) · [Docs](docs)

</div>

## Quick start

You need Docker with Compose.

```sh
git clone https://github.com/wyatts97/storedit && cd storedit
cp compose.example.yaml compose.yaml
# edit compose.yaml: replace /path/to/your/media with your photos folder
docker compose up -d
docker compose logs storedit   # shows the link to create your account
```

Open the link on port 8420. By default Storedit is **sandboxed**: it never changes your media folder, and everything it
makes goes in `./data`. In **live** mode, deleting and renaming change your files too, and an admin can choose to save
new files there. [Sandboxed or live](docs/install.md#sandboxed-or-live) explains the switch.

**On an iPhone or iPad,** tap **Options** in the photo picker and set **Format** to **Current** when you upload. Otherwise iOS
may convert everything first, which can take minutes and looks as if nothing happens.
[More about iPhones](docs/guide.md#on-an-iphone-set-format-to-current).

For access from outside your network, put it behind your own https proxy (Caddy, nginx or cloudflared).
[Install](docs/install.md) covers that, every option, running without Docker, and backups.

## Features

**Library**
- Uses your existing folders in place and picks up new files on its own
- Fast grid, full-screen viewer, albums, tags, favourites, descriptions, search and trash
- Sort by date, size, length, type or name, and filter by date, size, length and type, to find your biggest files at once
- Automatic tags, if you turn them on: 4K, 1080p, HDR, Edited, Finalized, Compressed
- Finds duplicates by itself, identical or only looking the same, and compares them side by side
- JPEG, PNG, GIF, WebP, HEIC and RAW photos, with the HDR of iPhone photos; MP4, MOV, M4V, MKV and WebM videos
- Live Photos of iPhones and motion photos of Android phones play with a press
- A player with pictures above the seekbar, that also plays many files browsers cannot open by themselves, with no converting first
- Resumable uploads that show every file with its picture and progress, filed by date in plain folders: year and month, year, day, or one folder
- Download a selection or a whole album as one zip
- Correct dates, one at a time or many together, even from the names of screenshots and chat pictures
- Daily copies of the database with your albums, tags and edits, and one before each update to it
- Library backup to another disk or an S3 cloud, such as Backblaze B2 or Cloudflare R2: only what is new is copied, when you ask or every day or week
- Back up a phone's camera roll: only what is missing is sent, and an interrupted backup carries on where it stopped
- Pictures as small or large as you like, with a pinch on a phone, and zoom into opened photos and videos, in the editor too
- New uploads slide into the timeline as they arrive, from any device, without a refresh
- A locked album for each account, behind a PIN, and as many private albums as you like, that no one else sees in Storedit
- Several accounts, passkeys to sign in with a fingerprint or face, a list of devices to sign out, installable on a phone's home screen, with sharing to Storedit from Android's gallery

**Editing**
- Photos: light, colour, filters, crop, straighten, turn and mirror
- Videos: trim, cut out the middle, light, colour, filters, crop, turn, speed, mute, join clips, save a frame
- MP4 cuts in seconds without touching the picture; picture and sound checked to be in step; every version kept, the original always one click away
- HDR videos stay HDR in every edit

**Convert and share**
- Compress videos and photos with your own settings, from three presets to CRF, bitrate, codec and ffmpeg options: see the saving before you start
- Fit a video under a size such as Discord's limit, or convert to H.264, HEVC, AV1, GIF, JPEG, PNG or WebP
- Turn HDR videos into SDR ones that look right on every screen
- Hardware encoding on AMD and Intel graphics, and NVIDIA (not tried on a real card yet), with a queue that survives restarts
- Share links for files and albums with password, expiry and downloads, all at once as a zip, with previews in Discord
- Upload links, so that others can send you photos and videos without an account

**Video studio and designs**
- Multi-track timeline for video, photos, music and text, exported on the server up to 4K
- Layered designs of photos, text and shapes for thumbnails, posts and banners
- Remove the background of a photo in a design. Your browser does it, so photos go to no other service
- Erase parts of a photo by hand and paint them back, without changing the photo itself

**Moving from Immich**
- Copies every photo and video with albums, tags, descriptions, favourites, archive and trash. See
  [Coming from Immich](docs/guide.md#coming-from-immich)

## Compared with Immich

Both with their default Docker Compose setup, on the same Linux machine (8 cores, 8 GB of memory), given the same 300
photos of 12 megapixels. [How it was measured](docs/benchmarks.md).

| | Storedit | Immich 4.0 |
| --- | --- | --- |
| Containers | 1 | 4: server, machine learning, PostgreSQL, Valkey |
| Download | 162 MB | 1.14 GB |
| Memory after starting | 8 MB | 1.8 GB |
| Memory when idle after the import | 16 MB | 2.5 GB |
| Thumbnails for 300 photos | 73 seconds | 349 seconds |

Immich does more with that: it backs up phones automatically, finds faces, and searches by what is in the picture and
by text in it. Pick Immich for those, Ente for end-to-end encryption, or PhotoPrism for a large archive sorted for you.
Pick Storedit for a fast library you also edit, convert and share from.

## Tech stack

| Part | Built with |
| --- | --- |
| Server | Go, one binary with the web app embedded |
| Database | SQLite ([modernc.org/sqlite](https://modernc.org/sqlite), pure Go) |
| Media | ffmpeg and ffprobe, with VAAPI and Quick Sync for AMD and Intel graphics, and NVENC for NVIDIA |
| Web app | React, TypeScript and Vite, with [Ark UI](https://ark-ui.com) and [Phosphor](https://phosphoricons.com) icons |
| Studio and designs | WebGL 2 and Web Audio in the browser; exports by ffmpeg on the server |
| Container | Alpine Linux with ffmpeg and the graphics drivers you pick, or Debian for NVIDIA cards |

## Roadmap

- On this day, and a slideshow
- A ready-made Docker image, so that nobody has to build it
- Design templates, brand colours, fonts and logos, and one design resized to many formats
- Phone app with automatic backup
- Optional local AI for captions
- Developing RAW photos from the sensor's own data, and HDR in studio videos

## Documentation

- [Install](docs/install.md): Docker, building from source, options, backups, https
- [Using Storedit](docs/guide.md): every part of the app, with keyboard shortcuts
- [Benchmarks](docs/benchmarks.md): how the comparison above was measured
- [Development](docs/development.md): the code, the interface and the tests

## Licence

[AGPL-3.0](LICENSE). You can use, change and share Storedit. If you run a changed version for other people over a
network, you must offer them its source code.

`internal/jpegscale` is adapted from Go's JPEG decoder and keeps its BSD licence. The icons in `web/src/icons.tsx` are
from [Phosphor](https://phosphoricons.com), under the MIT licence.
The player is [Video.js](https://videojs.org) (Apache-2.0), and [Mediabunny](https://mediabunny.dev) (MPL-2.0) repacks files for it.
Backgrounds are removed by [BiRefNet lite](https://huggingface.co/onnx-community/BiRefNet_lite-ONNX) (MIT), which the server
downloads when it is first used, with [Transformers.js](https://github.com/huggingface/transformers.js) (Apache-2.0) and
[ONNX Runtime](https://onnxruntime.ai) (MIT).
