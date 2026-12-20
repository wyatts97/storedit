<div align="center">

# Storedit

**A self-hosted library for your photos and videos, with the editing built in.**

Browse a large library quickly, fix a photo or cut a clip in seconds, shrink a video to fit Discord, share a link, put
videos together on a timeline, and lay photos and text into a thumbnail, all in one place on your own server.

![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![React 19](https://img.shields.io/badge/React-19-149ECA?logo=react&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-built%20in-003B57?logo=sqlite&logoColor=white)
![Docker](https://img.shields.io/badge/Docker-one%20container-2496ED?logo=docker&logoColor=white)
[![Licence: AGPL-3.0](https://img.shields.io/badge/licence-AGPL--3.0-d97757)](LICENSE)

[Quick start](#quick-start) · [Features](#features) · [Compared with others](#compared-with-other-self-hosted-apps) ·
[Tech stack](#tech-stack) · [Roadmap](#roadmap) · [Docs](docs)

</div>

## Why Storedit

Most self-hosted photo apps are built to back up a phone and find faces. Storedit is built for people who **make
things** with their media: it is a fast library first, with quick edits, conversion, sharing, a video studio and a design
editor on top.

- **Fast.** The library shows 50,000 files in about 0.15 seconds and scrolls at 60 frames a second, even on a 2017 laptop.
- **Your folders stay yours.** Storedit reads your media folder where it is and never writes to it. Edits are a list of
  changes kept beside the file, so the original is always one click away.
- **Lean.** One container of about 162 MB, using 17 MB of memory after starting. No separate database, cache or machine
  learning server to run.
- **Uses your graphics card.** AMD and Intel cards encode videos when they can, and the processor takes over when they
  cannot.

## Features

**Library**
- Reads your existing folders in place, and finds new files by itself
- HEIC photos from iPhones and other phones, shown as JPEG in the browser and downloaded as they are
- Moves over from Immich: copies every photo and video, with albums, tags, favourites, archive and trash
- Uploads and imports filed in plain folders by year and month, or by year, by day or in one folder
- Smooth grid, full-screen viewer with zoom and swiping, videos that play when the mouse rests on them
- Albums, tags, favourites, search and a trash with undo
- Uploads by button or drag and drop, in pieces that carry on after a broken connection
- Right-click menus, renaming with a double click, several accounts with admins
- Installable on a phone's home screen

**Quick edits**
- Photos: exposure, contrast, highlights, shadows, warmth, colour, filters, crop, straighten, turn and mirror
- Videos: cut the ends or the middle, crop, turn, change speed, remove the sound, save a frame as a photo, join clips
- Cutting an MP4 takes seconds and loses no quality
- Copy one photo's edits onto many, keep every saved version, and go back to the original at any time

**Convert and share**
- Fit a video under a size, such as Discord's upload limit, or convert to MP4 (H.264, HEVC, AV1), GIF, JPEG, PNG or WebP
- A queue with progress, pause and cancel that carries on after a restart
- Rules, such as a smaller copy of every video over 500 MB
- Share links for files and albums, with a password, end date and download choice, that play inside Discord

**Video studio**
- A timeline with any number of tracks for video, photos, music and text, filled from your library
- Move, size and turn clips on the picture; transitions, fades, speed, volume, colour and filters
- Exports on the server from the originals, up to 4K, so you can close the page
- Light stand-in copies make 4K and HEVC smooth to edit

**Designs**
- Layers of photos, text and shapes in one picture, such as a video thumbnail or a post
- Crops, rounded and soft edges, fades, colour and filters on each photo
- Sizes for thumbnails, posts, stories, banners and print, or your own
- Saved as JPEG, PNG or WebP into your library, and reopened later to change the words

## Quick start

You need Docker with Compose. Get this repository, then open `compose.yaml` and put the path of your media folder in place
of `/path/to/your/media`.

```
docker compose up -d
docker compose logs storedit
```

The log has a link for creating your account. Open it with your server's address in place of `ADDRESS-OF-THIS-SERVER`,
on port 8420.

To use it from other computers, put it behind https with Caddy, nginx or cloudflared: Storedit does not include https on
purpose, so it fits whatever you already run. [Install](docs/install.md) has examples for all three, every option,
running without Docker, and what to back up.

To update, get the new version of this repository and run `docker compose up -d --build`.

## Compared with other self-hosted apps

Checked in December 2026. Corrections are welcome.

| | Storedit | Immich | PhotoPrism | Ente | Nextcloud Memories | Fireshare |
| --- | --- | --- | --- | --- | --- | --- |
| Made for | Storing and editing together | Phone backup and finding photos | Sorting large photo archives | Encrypted photo backup | Photos inside Nextcloud | Sharing game clips |
| Uses your folders in place | Yes, read only | Yes, as external libraries | Yes | No, it keeps encrypted copies | Yes, Nextcloud folders | Yes |
| HEIC photos | Yes | Yes | Yes | Yes | Yes | No |
| Photo editing | Light, colour, filters, crop, copy to many | Crop, rotate, mirror | Rotate | Not checked | A basic editor | None found |
| Video editing | Cuts, joins, crop, speed, and a multi-track studio | None yet | None found | Trim, crop, rotate, on phones | None found | Trim |
| Layered designs | Yes | None found | None found | None found | None found | None found |
| Face recognition and smart search | No | Yes | Yes | Yes | Yes, with Recognize | No |
| Phone app with backup | No, the web app installs on phones | Yes | No | Yes | Yes, Nextcloud's app | No |
| Written in | Go and React | TypeScript | Go | Go and Dart | PHP and Vue | Python and React |
| Licence | AGPL-3.0 | AGPL-3.0 | AGPL-based | AGPL-3.0 | AGPL-3.0 | GPL-3.0 |

**Pick another app** if you want automatic backup from your phone or searching by faces and things in the picture
(Immich), end-to-end encryption (Ente), or a large archive sorted for you (PhotoPrism). Storedit is for keeping a library
you also edit, convert and share from.

## Tech stack

| Part | Built with |
| --- | --- |
| Server | Go, as one program with the interface inside it |
| Database | SQLite, through [modernc.org/sqlite](https://modernc.org/sqlite), in pure Go |
| Video and thumbnails | ffmpeg and ffprobe, with VAAPI and Quick Sync for AMD and Intel graphics |
| Photos | Go's own decoders, and a JPEG reader that decodes at a fraction of the size for thumbnails |
| Interface | React 19, TypeScript and Vite, with [Ark UI](https://ark-ui.com) controls and [Lucide](https://lucide.dev) icons |
| Studio and designs | WebGL 2 and Web Audio in the browser; video exports by ffmpeg on the server |
| Container | Alpine Linux, ffmpeg and the graphics drivers you choose: 162 MB compressed, or 65 MB without drivers |

## Speed

Measured on a 2017 laptop with an Intel i5-8350U. How each was measured is in the [results of each phase](docs).

| | |
| --- | --- |
| First paint with 50,000 files | 0.15 seconds, or 0.3 the first time |
| Scrolling 50,000 files | 60 frames a second |
| Memory with 50,000 files | 97 MB; the container uses 17 MB after starting |
| Cutting the middle out of a 400 MB 4K video | 1.7 seconds, without losing quality |
| A one-minute vertical video with music and a title, on Intel graphics | 32 seconds |
| The interface | about 100 KB of compressed script; the editors load only when opened |

## Roadmap

- [x] **Phase 0, prove it:** scanning and scrolling 50,000 files, and matching an export to its preview
- [x] **Phase 1, the library:** grid, viewer, uploads, accounts, albums, tags and search
- [x] **Phase 2, quick edits:** photo and video edits that never change the original
- [x] **Phase 3, convert and share:** conversion, graphics card encoding, the queue, share links, Docker
- [x] **Phase 4, video studio:** a multi-track timeline with exports on the server
- [x] **Phase 5, designs:** layers of photos, text and shapes
- [ ] **Phase 6, design studio:** templates, brand colours, fonts and logos, one design resized to many formats, comments
  and review links
- [ ] **Phase 7, reach:** a phone app with automatic backup, optional local AI for captions and background removal,
  plugins, editing together

Also not there yet: RAW files, healing, HDR in HEIC photos (they are shown in ordinary colour), and NVIDIA cards in the
container.

Since phase 5: HEIC photos, and moving over from Immich. See [Coming from Immich](docs/guide.md#coming-from-immich).

## Documentation

- [Install](docs/install.md): Docker, building it yourself, options, backups, https
- [Using Storedit](docs/guide.md): every part of the app and its keys
- [Working on Storedit](docs/development.md): the code, the interface and the tests
- [Results of each phase](docs): what was built and measured

## Licence

Storedit is free software under the [GNU Affero General Public License, version 3](LICENSE). You can use, change and share
it. If you change it and let other people use it over a network, you have to offer them your changed source code too.

`internal/jpegscale` is adapted from Go's JPEG decoder and keeps its BSD licence, in that folder.
