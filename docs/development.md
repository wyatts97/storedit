# Working on Storedit

How the code is laid out, and how to change and test it. To build it, see [Run it without Docker](install.md#run-it-without-docker).
`npm run dev` in `web` starts the interface with live reloading, and passes `/api` on to a Storedit already running on
port 8420.

## What is where

| Folder | What it holds |
| --- | --- |
| `cmd/storedit` | The server program |
| `internal/meta` | Reads size, date and length from file headers |
| `internal/scan` | Keeps the index in line with the media folder |
| `internal/thumb` | Makes and caches thumbnails |
| `internal/alike` | Tells whether two pictures look the same, for finding duplicates |
| `internal/edit` | Draws edited photos. The browser does the same sums in `web/src/edit/recipe.ts` |
| `internal/clip` | Cuts, converts and joins videos with ffmpeg, makes studio exports in `timeline.go`, and finds the graphics card |
| `internal/cutout` | Downloads the model that removes backgrounds, and rewrites it to need a quarter of the memory. `web/src/design/cutout.worker.ts` runs it |
| `internal/jpegscale` | Reads photos at a fraction of their size, adapted from Go's own decoder (BSD) |
| `internal/mirror` | Copies folders to another disk or an S3 cloud, for the library backup |
| `internal/server` | Web addresses, accounts, uploads, albums, tags, edits, sharing and projects |
| `internal/store` | The SQLite database |
| `web` | The library interface (React and [Ark UI](https://ark-ui.com)) |
| `web/src/player` | The player. `watch.ts` lets the browser play a file first, and has `repack.ts` copy it into MP4 pieces with Mediabunny when that fails or is silent; `room.ts` keeps the part around the current moment |
| `web/src/studio` | The studio. `project.ts` has the rules of the timeline, which `timeline.go` follows on the server |
| `web/src/design` | Designs. `design.ts` has the layers, `erase.ts` the strokes of the eraser, `draw.ts` the finished picture, drawn by the same `studio/stage.ts` |
| `cmd/mklib` | Writes a large pretend library for speed tests |

## Change the interface

Menus, dialogs, switches, inputs and other controls are [Ark UI](https://ark-ui.com) components (MIT). Ark brings the
behaviour and no looks: `web/src/style.css` styles each part by its `data-scope` and `data-part`, with the colours at the
top. Import each one by itself, as in `@ark-ui/react/popover`.

Load larger ones only when they are first needed, as `Dialogs.tsx` and `Viewer.tsx` are. The photo grid is
custom: never put a component inside each tile, because thousands of them scroll past.

## How a change reaches the page

The page holds a list of the whole library, and after a change only fetches what is different
(`internal/server/library.go`, `web/src/changes.ts`). Code that changes what the list shows, such as a file's date, folder,
size or edit, has to call `s.changed(ids...)` once that is in the database. Without ids, every file is read again, which is
right but slower. A page that has an old list gets all of it, so nothing depends on the short way.

## Test it

```
go test ./...
cd web && npm test
```

Some checks of HEIC photos and video sound need ffmpeg 8.1, and are skipped with an older one. To run them anyway, use the
one in the Docker image, here for `internal/clip`; `internal/thumb` goes the same way:

```
CGO_ENABLED=0 go test -c -o /tmp/clip.test ./internal/clip
docker run --rm -v /tmp/clip.test:/clip.test:ro -v "$PWD":/src:ro -w /src/internal/clip --entrypoint /clip.test storedit
```

The app lists the licences of everything in it at `/licences.txt`. The npm packages are collected by the build. After
changing `go.mod`, run `go run ./cmd/licences > web/licences/go.txt`; a test fails until you do.

GitHub runs all of this for every push and pull request (`.github/workflows/test.yml`), with the ffmpeg of the image.

## Make a release

1. In `CHANGELOG.md`, give what is under "Not released yet" a heading with the version and the day, such as
   `## 1.2.3 (5 March 2027)`, and start a new empty "Not released yet" above it.
2. Commit and push that, then `git tag v1.2.3 && git push origin v1.2.3`.

`.github/workflows/release.yml` runs the tests, publishes the images to `ghcr.io/wyatts97/storedit` and makes the release from the
changelog. Nothing is published if a test fails. A new first number means that people have to do something when they update, and
they get it only after changing it in `compose.yaml`.

## What has to agree

A phone backing up and the server must agree on a file's sample, the SHA-256 of its first and last 64 KB:
`web/src/sample.test.ts` and `TestSampleMatchesThePage` in `internal/server/backup_test.go` check the same files.

The service worker is `web/sw.js`. The build writes it into `dist` with the list of files it keeps (see
`vite.config.ts`), so it only runs from a build served by Storedit, not from `npm run dev`. Browsers run it on
`localhost` or over https.

The browser shows an edit and the server makes it, so both have to calculate the same colours. Both are tested against
`internal/edit/testdata/looks.json`. After changing the sums on purpose, write it again with
`go test ./internal/edit -run TestLooks -update` and change the other side to match.
