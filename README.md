<h1 align="center">
  <img src="docs/images/hero.webp" alt="Storedit: self-hosted photo and video library with editing built in. The library on a computer, and the photo editor on a phone. Built with Go, SQLite, FFmpeg, React, TypeScript, Vite, WebGL and Docker.">
</h1>

<div align="center">

[Quick start](#quick-start) · [Features](#features) · [Good to know](#good-to-know) · [Compared](#compared-with-immich) ·
[Docs](docs) · [Licence](#licence)

</div>

Storedit keeps your photos and videos on your own server, and lets you edit, convert and share them in the same place. It
uses the folders you already have and never changes an original when you edit. It is one small container: no separate
database, no machine learning service, and [16 MB of memory](docs/benchmarks.md) when idle in our test.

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

- **A fast library.** Your folders as one timeline, with albums, tags, search, duplicates and phone backup.
- **Editing that keeps the original.** Light, colour, filters, crops and turns for photos and videos. Cut a video in seconds
  without losing quality.
- **Converting and compressing** on your own graphics card or processor, and you see the saving before you start.
- **Sharing by link,** with a password and an end date. Others can send you files by link too, without an account.
- **A video studio and a design tool,** for videos with several tracks, and for posters, thumbnails and banners.
- **Private where you want it.** Several accounts, passkeys, private albums, and a locked album behind a PIN.

| Editing a photo | Looking at one |
| --- | --- |
| ![The photo editor, with sliders for light and colour beside the photo](docs/images/editor.webp) | ![An opened photo, with its details, albums and actions beside it](docs/images/viewer.webp) |

<details>
<summary><b>Everything it does</b></summary>

**Library**
- Uses your existing folders in place and picks up new files on its own
- Fast grid, full-screen viewer, albums, tags, favourites, descriptions and trash
- Search by any words in names, folders, descriptions and tags, and by dates such as `march 2021`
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

</details>

## Good to know

- **Storedit is new.** Keep a copy of your photos somewhere else, as you should with any library. It can
  [make one itself](docs/guide.md#back-up-the-library).
- **Use https outside your home.** Storedit speaks plain http and expects your own proxy in front of it.
- **The locked album hides files, it does not encrypt them.** Whoever runs the server can still read them.
- **NVIDIA cards have not been tried** on real hardware yet. AMD and Intel graphics, and plain processors, have.
- **There is no phone app.** The web app installs on the home screen, and backs up while it is open.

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
- [Changelog](CHANGELOG.md): what is new

Found a bug, have an idea or want to help? See [CONTRIBUTING.md](CONTRIBUTING.md).

## Security

Found a way to get at photos you should not see? Please [report it privately](SECURITY.md), not in an issue.

## Licence

[AGPL-3.0](LICENSE). You can use, change and share Storedit. If you run a changed version for other people over a
network, you must offer them its source code.

Every library, font and icon in Storedit is listed with its licence at `/licences.txt` in the app. `internal/jpegscale` is adapted from Go's JPEG decoder and keeps its BSD licence. The icons in `web/src/icons.tsx` are
from [Phosphor](https://phosphoricons.com), under the MIT licence.
The player is [Video.js](https://videojs.org) (Apache-2.0), and [Mediabunny](https://mediabunny.dev) (MPL-2.0) repacks files for it.
Backgrounds are removed by [BiRefNet lite](https://huggingface.co/onnx-community/BiRefNet_lite-ONNX) (MIT), which the server
downloads when it is first used, with [Transformers.js](https://github.com/huggingface/transformers.js) (Apache-2.0) and
[ONNX Runtime](https://onnxruntime.ai) (MIT).
The photos in the screenshots are in the public domain: [where they come from](docs/images/CREDITS.md).
