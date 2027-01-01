# Changelog

What changed in Storedit, newest first. [Install](docs/install.md#run-it-with-docker) says how to update. Storedit copies its
database before an update changes it.

## Not released yet

Nothing yet.

## 1.0.0 (1 January 2027)

The first release: a self-hosted photo and video library with editing built in. The
[README](https://github.com/wyatts97/storedit#features) lists what it does, and
[Install](https://github.com/wyatts97/storedit/blob/main/docs/install.md) how to start.

- Ready-made Docker images, for Intel, AMD and ARM computers, and one for NVIDIA cards, which has not been tried on a real card yet
- **Settings > About** shows the version

If you built Storedit yourself before, you can keep doing that, or use `image: ghcr.io/wyatts97/storedit:1` in place of the `build`
lines in your `compose.yaml`. Your data stays as it is.

## Before 1.0.0

These have no numbers, so they are listed by the day they arrived.

### 31 December 2026

**New**
- A page with the covers of all albums, and shared albums that start empty
- Turn several photos or videos at once, from the menu or with `R`
- A bottom bar with Share in opened photos on phones, and a list of keyboard shortcuts under `?`
- Search matches each word by itself, and understands dates such as `march 2021`
- The source code is linked in the app, and `/licences.txt` lists everything Storedit is made with

**Better**
- After a change, pages fetch only what is different instead of the whole library
- Days with few pictures share a row
- The photo editor works in browsers without WebGL

**Fixed**
- Photos went missing from studio videos with ffmpeg before 9
- An edited video could keep showing its old version
- HEIC photos from phones came out wrong with ffmpeg before 8.1. They are now refused with a message
- The Docker image for NVIDIA cards has ffmpeg 9.1 instead of 7.1, and shows those photos too

### 23 December 2026

**New**
- Copy the library to another disk or an S3 cloud
- Descriptions for photos and videos, also brought over from Immich
- Live Photos and motion photos play
- Remove the background of a photo in a design, erase parts by hand, and zoom while you work
- A time zone for files that do not say theirs
- Downloads on an iPhone use the share sheet, a swipe down closes a photo, and a tap on the clock goes back to the top

**When updating**
- `compose.yaml` is now your own file, made from `compose.example.yaml`. Keep a copy of yours before `git pull`

### 22 December 2026

**New**
- A locked album behind a PIN, private albums, upload links and passkeys
- Light, colour and filters for videos
- RAW photos, by the picture inside them, and HDR that stays HDR
- Turn HDR videos into SDR ones
- Albums, links and projects have an owner, and accounts a list of devices
- A Docker image for NVIDIA cards, not tried on a real one yet

**Better**
- Edited videos are checked to keep picture and sound in step

### 21 December 2026

**New**
- A player that also plays many files browsers cannot open, with pictures above the seekbar
- Compress photos and videos with your own settings, and see the saving first
- Change dates, and download many files as one zip
- Daily copies of the database, and a way to restore them
- Automatic tags

### 20 December 2026

The first version: the library, editing, converting, sharing, the video studio and designs, and then phone backup, HEIC
photos, importing from Immich, duplicates, sorting and live mode.
