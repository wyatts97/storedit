# Storedit

Store your photos and videos, and edit them in the same place. Self-hosted, built for speed.

Browse a large library quickly, make quick edits, shrink and convert videos, share links that play in Discord, and put
videos together on a timeline in the studio, and lay photos, text and shapes into one picture in designs. What was built
and measured is in [docs](docs).

**Your media folder is only ever read.** Uploads, edits, thumbnails, accounts and the index go in the data folder.

## Run it with Docker

You need Docker with Compose, and this folder. Open `compose.yaml`, put in your media folder, then:

```
docker compose up -d
docker compose logs storedit
```

The log has a link for creating your account. Put your server's address in place of `ADDRESS-OF-THIS-SERVER`. To update,
get the new version of this folder and run `docker compose up -d --build`.

It is one container. The image is about 162 MB compressed and 427 MB on disk, or 65 MB compressed without graphics
drivers. The choices are in `compose.yaml`:

- **Graphics card.** Storedit tries an AMD or Intel card when it starts, and uses the processor if it does not work.
  Settings shows which one it is. `GPU: amd` or `GPU: intel` leaves out the other driver, and `none` leaves out both.
  Remove the `devices` lines if the computer has no `/dev/dri`. NVIDIA cards are not supported in this image.
- **Who owns the files.** The container gives up root as soon as it starts, and runs as `STOREDIT_USER`. That user needs to
  be able to read your media folder.

Every option below can be set under `environment` as `STOREDIT_` and its name, such as `STOREDIT_EVERY: 15m`.

## Run it without Docker

You need Go 1.27, Node 26 and ffmpeg, which includes ffprobe. Without ffmpeg the library runs, but videos have no
thumbnails and cannot be edited, converted or shared.

```
cd web && npm ci && npm run build && cd ..
go build -o bin/ ./cmd/storedit
bin/storedit -media /path/to/your/media
```

Storedit prints a link in the terminal for creating your account. Open that.

| Option | What it does |
| --- | --- |
| `-media` | Your folder of photos and videos |
| `-data` | Where the index, accounts and thumbnails go. Default: `data` |
| `-uploads` | Where uploads and finished videos go. Default: `uploads` inside the data folder. Keep it outside the media folder |
| `-addr` | Address to listen on. Default: only this computer, port 8420 |
| `-url` | The address people open, if it is behind a proxy |
| `-gpu` | What encodes videos: `auto` (default), `off`, `vaapi` (AMD and Intel on Linux), `qsv` (Intel), `nvenc` (NVIDIA, not tested yet) or `amf` (AMD on Windows, not tested yet) |
| `-every` | How often to look for new files. Default: `1h` |
| `-user` | User and group to run as when started by root, such as `1000:1000`. Not on Windows |
| `-reset-password NAME` | Gives an account a new password, prints it and stops |

In Docker: `docker compose exec storedit storedit -reset-password NAME`.

**Back up** the data folder and the uploads folder. The `thumbs` folder can be left out; it is made again. Edits are in
the database in the data folder. The edited videos in `.edited`, inside the uploads folder, are best kept in the backup:
Storedit only makes one again when you choose that version.

JPEG, PNG, GIF and WebP photos and MP4, MOV, M4V, MKV and WebM videos are shown. HEIC is not supported yet.

## Edit

Open a photo or video and press **Edit** (or `e`). Saving never changes the file: Storedit keeps a list of what you did,
and every saved version stays in the file's details, with the original.

- **Photos:** light and colour, filters, crop, straighten, turn and mirror. "Copy edits" puts the same light and colour on
  as many other photos as you select.
- **Videos:** cut the ends or the middle, crop, turn, change speed, remove the sound, or save a frame as a photo. Select
  several videos to join them.
- **Cutting an MP4 or MOV takes seconds** and loses no quality, because the video is copied. Each kept part then starts at
  the nearest earlier point where that is possible. "Exact", cropping, mirroring and speed encode the video again, which
  is slower. Videos are made one at a time, and go on after a restart.
- **Edited videos take space.** Each version is a file of its own. Versions no longer shown are removed after a day, and
  made again if you go back to them.

Keys while cutting: space plays, `s` splits, `i` and `o` set the start and end, Delete removes a part, and the arrows
move one frame, or a second with Shift.

## Put videos together in the studio

Press **Open in studio** on a file, select several and press **Studio**, or start an empty project from the list of projects.

- **Drag** videos, photos, music and text to the timeline, or press `+` on them. Every track lies over the ones below it,
  and a clip without room gets a track of its own, so nothing is ever overwritten.
- **On the picture**, drag a clip to move it, a corner to change its size and the top dot to turn it. Everything else is on
  the right: colour, filters, speed, volume, fades and transitions.
- **Music** is uploaded or read from your media folder: MP3, M4A, AAC, WAV, FLAC, OGG and Opus. It shows only in the studio.
- **Projects save by themselves**, and never change or copy your files.
- **Export** runs on the server, so you can close the page. The video lands in your library, in the folder Studio.
- **Heavy videos**, such as 4K or HEVC, get a lighter copy to work with the first time you use them. Exports always use the
  original. Copies nobody used for a month are deleted.

Keys: space plays, `s` splits, Delete removes a clip, and with Shift also closes the gap. The arrows move one frame, or a
second with Shift. `n` switches snapping, Ctrl and the wheel zooms, and dragging with Alt makes a copy. The studio needs a
window at least 900 pixels wide, so it does not open on phones.

## Make pictures in designs

A design lays photos, text and shapes on top of each other in one picture, such as a video thumbnail or a post. Press
**Design** on a photo, **Use in a design** in the menu of several, or **New design** in the list of projects. With several
photos, the first fills the background and the others go along the bottom.

- **Drag** photos, text and shapes onto the design, or press `+` on them. Each one is a layer, listed top first on the
  right, where you drag them higher or lower, hide them and pick them.
- **On the picture**, drag a layer to move it, a corner to change its size and the top dot to turn it. Dragging a side
  crops a photo or stretches a shape. Layers hold on to the middle and edges of the design and of each other.
- **Edges** of photos and shapes can be rounded, made into an ellipse, softened, or faded out towards one side.
- **Sizes** for video thumbnails, posts, stories, banners and print, or your own up to 8000 pixels. Changing the size keeps
  every layer in place. The background is a colour, or see-through.
- **Designs save by themselves**, and never change your photos. Reopen one from the list of projects to change the words.
- **Save picture** draws it in the browser at full size from the original photos, as JPEG, PNG or WebP, from half the size
  up to three times. It lands in your library, in the folder Designs, or is downloaded.

Keys: Delete removes, Ctrl+D duplicates, Ctrl+C, X and V copy, cut and paste, Ctrl+A picks all. The arrows move a pixel, or
ten with Shift. `[` and `]` move a layer down or up, Enter types in a text layer and Escape lets go. Designs need a window
at least 900 pixels wide. RAW files, healing and HEIC photos are not there yet.

## Organise

- **Right-click a picture** for everything you can do with it. With several selected, the menu acts on all of them. On a
  phone, hold a picture to select it and press More.
- **Double-click a name** in the details to change it, or press `F2`. Files in your media folder keep their name on disk: the
  new name is kept in Storedit, and downloads use it.

## Convert

**Convert** always makes a new file and leaves the old one as it is.

- **Fit a size** makes the best video that stays under a number of megabytes, such as Discord's limit of 20 MB.
- **Choose a format** makes MP4 (H.264, HEVC or AV1) or a GIF from a video, and JPEG, PNG or WebP from a photo.
- **Rules**, in Settings, do it by themselves, such as a smaller copy of every video over 500 MB.

The list at the bottom shows what is being made. You can pause it, cancel one or cancel all.

## Share

**Share** makes a link for one file, several files or an album. Whoever has it needs no account. You can add a title, a
password and an end date, allow downloads of the original files, and see how often it was opened. "Shared links" lists
them all, and removing one stops it at once.

Videos that browsers or phones may not play are shared as a lighter copy, up to 1080p. The details of your photos, such as
the place, are not in shared pictures unless you allow the originals.

**Discord** plays the video in the chat if the link is an https address that Discord can reach, so set `-url` first. It
remembers a link for about half an hour, so a new title can take that long to show. For a link with
a password it shows neither the title nor a picture.

## Open it from another computer

**You need https for this.** Without it:

- Passwords and files cross the network unprotected.
- Phones cannot install Storedit on the home screen.

Storedit does not include https. Put it behind a reverse proxy you run, such as Caddy, nginx or cloudflared, and tell
it the address people will open:

```
bin/storedit -media /path/to/your/media -url https://media.example.com
```

You can set `STOREDIT_URL` instead of `-url`. Separate several addresses with commas. With it set, saving works from
that address whatever host name the proxy passes on.

- **Use a whole domain or subdomain**, not a folder such as `example.com/storedit`.
- **With Docker**, set `STOREDIT_URL` in `compose.yaml`. If the proxy runs on the same computer, change the port to
  `"127.0.0.1:8420:8420"`, so that nobody can go around it. If the proxy is a container too, put both on one Docker
  network, use `http://storedit:8420`, and remove `ports`.
- **Without Docker**, Storedit only listens to its own computer by default. If the proxy is somewhere else, add
  `-addr 0.0.0.0:8420`, and make sure only the proxy can reach that port.
- **Allow large requests.** Uploads are sent in pieces of 16 MB, and Nginx refuses anything over 1 MB unless told otherwise.
- **Pass on the visitor's address** in `X-Forwarded-For`, as Caddy and cloudflared do by themselves. Storedit slows down
  password guessing by address; without it, one person's wrong guesses lock out everybody for ten minutes.

Caddy gets the certificate itself:

```
media.example.com {
	reverse_proxy 127.0.0.1:8420
}
```

Nginx, inside a `server` block that already has your certificate:

```
location / {
    proxy_pass http://127.0.0.1:8420;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    client_max_body_size 0;
    proxy_request_buffering off;
}
```

Cloudflared, in `config.yml`:

```
ingress:
  - hostname: media.example.com
    service: http://127.0.0.1:8420
  - service: http_status:404
```

## What is where

| Folder | What it holds |
| --- | --- |
| `cmd/storedit` | The server program |
| `internal/meta` | Reads size, date and length from file headers |
| `internal/scan` | Keeps the index in line with the media folder |
| `internal/thumb` | Makes and caches thumbnails |
| `internal/edit` | Draws edited photos. The browser does the same sums in `web/src/edit/recipe.ts` |
| `internal/clip` | Cuts, converts and joins videos with ffmpeg, makes studio exports in `timeline.go`, and finds the graphics card |
| `internal/jpegscale` | Reads photos at a fraction of their size, adapted from Go's own decoder (BSD) |
| `internal/server` | Web addresses, accounts, uploads, albums, tags, edits, sharing and projects |
| `internal/store` | The SQLite database |
| `web` | The library interface (React and [Ark UI](https://ark-ui.com)) |
| `web/src/studio` | The studio. `project.ts` has the rules of the timeline, which `timeline.go` follows on the server |
| `web/src/design` | Designs. `design.ts` has the layers, `draw.ts` the finished picture, drawn by the same `studio/stage.ts` |
| `cmd/mklib` | Writes a large pretend library for speed tests |

## Change the interface

Menus, dialogs, switches, inputs and other controls are [Ark UI](https://ark-ui.com) components (MIT). Ark brings the
behaviour and no looks: `web/src/style.css` styles each part by its `data-scope` and `data-part`, with the colours at the
top. Import each one by itself, as in `@ark-ui/react/popover`.

Load larger ones only when they are first needed, as `Dialogs.tsx` and `Viewer.tsx` are. The photo grid is
custom: never put a component inside each tile, because thousands of them scroll past.

## Test it

```
go test ./...
cd web && npm test
```

The browser shows an edit and the server makes it, so both have to calculate the same colours. Both are tested against
`internal/edit/testdata/looks.json`. After changing the sums on purpose, write it again with
`go test ./internal/edit -run TestLooks -update` and change the other side to match.
