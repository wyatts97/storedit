# Install Storedit

Storedit is one program, with ffmpeg beside it. Run it in Docker, which brings everything, or build it yourself.

- [Sandboxed or live](#sandboxed-or-live)
- [Run it with Docker](#run-it-with-docker)
- [Run it without Docker](#run-it-without-docker)
- [Options](#options)
- [Back up](#back-up)
- [Coming from Immich](#coming-from-immich)
- [Open it from another computer](#open-it-from-another-computer)

## Sandboxed or live

Storedit has two modes for your media folder.

| | Sandboxed (the default) | Live |
| --- | --- | --- |
| Your files | Never changed | Changed by what you do in Storedit |
| Delete forever | Removes the file from Storedit; it stays in the folder | Deletes the file from the folder |
| Rename | Changes the name shown in Storedit | Renames the file |
| Uploads, imports and exports | Saved in Storedit's uploads folder | The uploads folder, or the media folder if an admin picks it in Settings |
| Edits | Kept beside the file; the original never changes | The same |

To go live with Docker, remove `:ro` from the media folder in `compose.yaml` and set `STOREDIT_MODE: live`. Without
Docker, start it with `-mode live`. Storedit checks that it can write to the folder when it starts. If it cannot, it
stays sandboxed and says so in its log and in **Settings > Files and folders**, where a badge shows the mode.

Both are needed on purpose, so that a folder mounted writable by mistake does not let Storedit delete anything. Edits
never overwrite an original in either mode.

## Run it with Docker

You need Docker with Compose, on a 64-bit Intel, AMD or ARM computer. Make a folder for Storedit and get its settings:

```
mkdir storedit && cd storedit
curl -fLO https://github.com/wyatts97/storedit/releases/latest/download/compose.yaml
```

Open `compose.yaml`, put in your media folder, then:

```
docker compose up -d
docker compose logs storedit
```

The log has a link for creating your account. Put your server's address in place of `ADDRESS-OF-THIS-SERVER`.

To update:

```
docker compose pull
docker compose up -d
```

The [changelog](../CHANGELOG.md) says what is new. `:1` in `compose.yaml` follows every version that starts with 1. Write a
whole one, such as `:1.0.0`, to stay on it. **Settings > About** shows which one runs.

It is one container. The image is about 162 MB compressed and 427 MB on disk. The choices are in `compose.yaml`:

- **Graphics card.** Storedit tries an AMD or Intel card when it starts, and uses the processor if it does not work.
  **Settings > Converting** shows which one it is. Remove the `devices` lines if the computer has no `/dev/dri`.
- **NVIDIA card.** Install the NVIDIA driver, 530.41.03 or newer, and the [NVIDIA Container
  Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) on the computer. In
  `compose.yaml`, use the image that ends in `-nvidia`, take the `#` off `gpus: all`, and remove the `devices` lines. This
  image is built on Debian. It has not been tried on a real card yet, so look at **Settings > Converting** after the first
  start.
- **Who owns the files.** The container gives up root as soon as it starts, and runs as `STOREDIT_USER`. That user needs to
  be able to read your media folder, and to write to it in live mode.

Every option below can be set under `environment` as `STOREDIT_` and its name, such as `STOREDIT_EVERY: 15m`.

### Build the image yourself

Get the source code, and use the example settings in it:

```
git clone https://github.com/wyatts97/storedit && cd storedit
cp compose.example.yaml compose.yaml
```

In `compose.yaml`, put a `#` before `image` and take it off the lines under `build`. `GPU: amd` or `GPU: intel` leaves out the
other driver, and `none` leaves out both, for an image of 65 MB compressed. Start it with `docker compose up -d --build`, and
update with `git pull` and the same command.

## Run it without Docker

You need Go 1.27, Node 26 and ffmpeg 8.1 or newer, which includes ffprobe. Without ffmpeg the library runs, but videos have no
thumbnails and cannot be edited, converted or shared. Many systems still come with an older one, such as Debian 13 with 7.1:
`ffmpeg -version` shows yours. Storedit works with it, except that HEIC photos from phones are not shown and a few videos
cannot be edited. The Docker image brings its own.

```
cd web && npm ci && npm run build && cd ..
go build -o bin/ ./cmd/storedit
bin/storedit -media /path/to/your/media
```

Storedit prints a link in the terminal for creating your account. Open that.

## Options

| Option | What it does |
| --- | --- |
| `-media` | Your folder of photos and videos |
| `-mode` | `sandboxed` (default) never changes the media folder; `live` lets Storedit delete and rename files there, and save new ones there if an admin picks it. See [Sandboxed or live](#sandboxed-or-live) |
| `-data` | Where the index, accounts and thumbnails go. Default: `data` |
| `-uploads` | Where uploads and finished videos go when sandboxed, and Storedit's working files in both modes. Default: `uploads` inside the data folder. Keep it outside the media folder |
| `-backup` | A folder on another disk for the library backup, which an admin turns on in Settings. See [Back up](#back-up) |
| `-addr` | Address to listen on. Default: only this computer, port 8420 |
| `-url` | The address people open, if it is behind a proxy |
| `-gpu` | What encodes videos: `auto` (default), `off`, `vaapi` (AMD and Intel on Linux), `qsv` (Intel), `nvenc` (NVIDIA, not tested on a card yet) or `amf` (AMD on Windows, not tested yet) |
| `-every` | How often to look for new files while Storedit is used. Default: `1h`. When nobody has used it for that long, it rests, and looks as soon as someone opens it. With a rule in **Settings > Converting** it never rests |
| `-user` | User and group to run as when started by root, such as `1000:1000`. Not on Windows |
| `-reset-password NAME` | Gives an account a new password, prints it and stops |
| `-reset-pin NAME` | Takes the PIN off an account's [locked album](guide.md#locked-album) and stops. They choose a new one the next time they open it |
| `-restore NAME` | Goes back to a copy of the database and stops. `-restore list` shows them. See [Go back to a copy](#go-back-to-a-copy) |

In Docker: `docker compose exec storedit storedit -reset-password NAME`.

## Back up

Storedit can do it: **Settings > Library backup** keeps a second copy of the photos, videos and database on another disk, in a
cloud, or both. [Back up the library](guide.md#back-up-the-library) tells what is in it.

**On another disk.** Give Storedit a folder on that disk. In `compose.yaml`, take the `#` off the two lines about the backup and
put in the folder; without Docker, start it with `-backup /path/to/folder`. Then turn on **Another disk** in Settings.
`STOREDIT_USER` must be able to write there. Storedit puts a small file called `.storedit-backup` on the disk to know it by.
If it is missing, because the disk is not connected, nothing is written. After connecting it again, restart Storedit. A
folder that a network drive or `rclone mount` shows works as well.

**In a cloud.** Any that speaks S3 will do, such as Backblaze B2, Cloudflare R2, Wasabi, Amazon S3 or your own MinIO. Google
Drive and Dropbox do not. Make a private bucket there, and a key that may list, read, write and delete files in only that bucket.
Then press **Set up** in Settings and enter the address (often called the endpoint), the bucket and the key. The secret
key is kept in `backup.json` in the data folder, and is not part of any backup.

### Get everything back

The backup has the folders `media`, `uploads` and `database`, with the files as they were.

1. Copy `media` to your media folder, and what is in `uploads` to the uploads folder (`uploads` in the data folder, unless you
   chose another). Keep the dates of the files: `cp -a` does, and from a cloud `rclone copy` does, as Storedit writes the dates
   the way rclone reads them. With other tools, screenshots and other files without a date of their own get today's.
2. Put the newest file of `database` in the data folder. There is one for each day of the week.
3. With Docker, run `docker compose run --rm storedit -restore /data/storedit-monday.db`, with the name of that file. Without
   Docker, run `storedit -data /path/to/data -restore /path/to/storedit-monday.db`.
4. Start Storedit, and sign in with the account you had.

### Back up with your own tools

Back up the media folder, the data folder and the uploads folder. The `thumbs` folder can be left out; it is made again.
The edited videos in `.edited`, inside the uploads folder, are best kept in the backup: Storedit only makes one again when
you choose that version.

Edits, albums, tags, share links and accounts are in the database, `storedit.db` in the data folder. A backup of that file
made while Storedit runs may not work, so Storedit makes its own copies in the `copies` folder beside it:

- Once a day if something changed, also when nobody has used it since. The last 7 days with a copy are kept, one for each.
  With `-every 0` it only does this when it starts.
- Before a new version of Storedit updates the database. If that copy cannot be made, nothing is updated.

They are on the same disk as the database, so keep some elsewhere too: use the library backup, back up the `copies` folder, or download one in
**Settings > Files and folders**. **Copy now** there makes a new one, in place of today's. Keep them private, as they hold
the accounts and share links. Photos and videos are not in them.

### Go back to a copy

Stop Storedit first. With Docker:

```
docker compose stop
docker compose run --rm storedit -restore list
docker compose run --rm storedit -restore storedit-2026-12-21-031500.db
docker compose up -d
```

Without Docker, stop it and run `storedit -data /path/to/data -restore NAME`. The name can also be the path of a copy you
downloaded.

Everything goes back to how it was then, and everyone has to sign in again. Files added since stay, but without the albums,
tags and edits they were given. The database it replaces goes into `copies` as well, so you can change your mind. To go
back to an older version of Storedit, restore the copy named `before-update` first, then start that version.

JPEG, PNG, GIF, WebP, HEIC and [RAW](guide.md#edit) photos and MP4, MOV, M4V, MKV and WebM videos are shown. HEIC photos need ffmpeg, as videos
do; browsers are given a JPEG, and downloads are the original file.

## Coming from Immich

Storedit copies your photos and videos out of Immich through Immich's own API, so nothing needs mounting: see
[Coming from Immich](guide.md#coming-from-immich). The copies go where new files are saved (the uploads folder, unless you
picked the media folder in live mode), which needs room for the whole library.

## Open it from another computer

**You need https for this.** Without it:

- Passwords and files cross the network unprotected.
- [Passkeys](guide.md#accounts) do not work.
- Phones cannot install Storedit on the home screen, or share photos to it.
- A phone backing up cannot keep its screen on, so it stops sending when the screen turns off.

Uploading from an iPhone? [Set Format to Current](guide.md#on-an-iphone-set-format-to-current) in the photo picker, or it
can take minutes before anything is sent.

Storedit does not include https. Put it behind a reverse proxy you run, such as Caddy, nginx or cloudflared, and tell
it the address people will open:

```
bin/storedit -media /path/to/your/media -url https://media.example.com
```

You can set `STOREDIT_URL` instead of `-url`. Separate several addresses with commas. With it set, saving works from
that address whatever host name the proxy passes on, and wrong passwords are counted for each visitor. Without it,
one person's wrong guesses lock out everybody behind the proxy for ten minutes.

- **Use a whole domain or subdomain**, not a folder such as `example.com/storedit`.
- **With Docker**, set `STOREDIT_URL` in `compose.yaml`. If the proxy runs on the same computer, change the port to
  `"127.0.0.1:8420:8420"`, so that nobody can go around it. If the proxy is a container too, put both on one Docker
  network, use `http://storedit:8420`, and remove `ports`.
- **Without Docker**, Storedit only listens to its own computer by default. If the proxy is somewhere else, add
  `-addr 0.0.0.0:8420`, and make sure only the proxy can reach that port.
- **Allow large requests.** Uploads are sent in pieces of 16 MB, and Nginx refuses anything over 1 MB unless told otherwise.
- **Pass on the visitor's address** in `X-Forwarded-For`, as Caddy and cloudflared do by themselves. Storedit slows down
  password guessing by address, and believes this one only when `STOREDIT_URL` or `-url` is set. Anyone who can go around
  the proxy could make one up, so keep Storedit's own port closed to others.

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
