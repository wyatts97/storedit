# Phase 7 plan: a locked folder

Planned on 20 December 2026. Nothing here is built yet; this page becomes the results once it is.

The goal is "lock a few photos with a PIN, and no other account can tell they are there". Today every account sees the
whole library; only favourites are each person's own, and the only password is on share links.

## The choices

- **A lock in the app, not encryption.** Files stay ordinary files on the server's disk. Anyone who can read that disk,
  or use the server's command line, can still get to them; the settings say so. A forgotten PIN loses nothing.
  Encrypting would make video playback, edits and conversions far harder, and a lost PIN would lose the files.
- **Each account has its own.** Nobody else sees what one person locked, admins included. Each person sets their own PIN.
- **Locked files move into Storedit's own folder**, so a NAS share or another app reading the media folder does not show
  them. In sandboxed mode Storedit never changes the media folder, so files there stay where they are and are only
  hidden in the app. The lock dialog says so.

## What it does

- A PIN, apart from the password, opens the locked folder. It closes again with the lock button, when the app is closed
  or signed out, and after 5 minutes without use.
- Lock or take out files from the grid and the viewer, one or many. When the folder is open, uploads can go straight in.
- Inside, files can be seen, downloaded and edited. Copies made from a locked file are locked too.
- Deleting a locked file deletes it for good, after asking, because the trash is shared by everyone.
- A locked file is in no one else's library, search, albums, tags, share links, job list or duplicate check.

## How it will work

### Keeping the files

- A new database version adds `locked` to `files`, the owner's account or 0, and `pin` to `users`, kept like passwords
  with Argon2id.
- A third place beside the media folder and Storedit's own: `store.Locked`, in `.locked/<account>/` inside the uploads
  folder. The ordinary scan skips folders that start with a dot, so this place gets its own pass.
- Locking moves the file with the existing `move()` and changes only its place and folder in the database. The number
  stays the same, so its edits, versions, tags and albums go with it.
- The moving part of a live photo, and edited and converted copies, are locked with the photo.

### Opening the folder

- `PUT /api/locked/pin` sets or changes the PIN, `POST /api/locked/unlock` opens the folder and `DELETE` closes it.
- Wrong PINs are slowed down by the same guard as wrong passwords.
- Which sessions have it open is kept in memory with a time limit, so a restart closes every locked folder.
- A forgotten PIN is reset from the command line, as a password can be, not from the people screen. Someone who is
  admin only in the app cannot quietly open another person's folder.

### Where a locked file could show

Most of it goes through three places:

- **`shown`** in `organise.go` gains `f.locked = 0`: the library, the counts of albums and tags, and thumbnail filling.
- **`load`** in `server.go` answers "not found" for a locked file unless it is the asker's and their folder is open. Not
  "forbidden", which would say it exists. Every address with a file number goes through it: the item, thumbnail,
  preview, file, edits, copies, frames, studio file, sound shape and conversion.
- **The studio** looks files up itself in three places (the media list and the two export checks). They get the same
  test, and a locked file shows as missing in someone else's project.

The rest ask the `files` table on their own and each need a look:

| Where | Today | Change |
| --- | --- | --- |
| Search | Answers every match | Leave out locked files |
| An item's copies and source | Lists every one | Leave out locked files |
| Duplicate check on upload | Would answer "already there" with the locked file, so the uploader's photo never shows | Compare only with the uploader's own locked files |
| Conversion rules | Would make a copy in the library | Skip locked files |
| Share links | Album links show the album's files | Leave out locked files; locking a file takes it out of links |
| The queue | Shows every file's name | "A locked file" to everyone else |
| Picture caching | Kept for a year in the browser | `no-store` for locked files, which also keeps them out of phase 6's service worker |

Removing an account that has locked files asks the admin to confirm that that many locked files are deleted for good,
without showing them.

### In the web app

- **Locked** in the menu asks for the PIN, or to choose one the first time.
- The locked grid reuses the library's grid with its own list from `GET /api/locked`, made for each request rather than
  kept with the shared library.
- **Lock** and **Take out of locked** in the file menu.
- In the locked folder the viewer has no share and no albums.
- Hiding the app, signing out or the time running out closes the folder and forgets its list.

## Checks for the results

| What | Wanted |
| --- | --- |
| Every address with a file number, asked for a locked file by another account, and by its owner with the folder closed | Not found, each one; a test goes over the list of addresses, so new ones are checked too |
| Search, albums, tags, share links, the queue and conversion rules, as another account | No sign of a locked file |
| Another account uploads the same photo | Kept as their own file, not called a copy |
| Lock and take out again | Same number, edits, versions and tags |
| Sandboxed: a file from the media folder | Stays in place, hidden in the app |
| Live mode or an upload | Moved into `.locked/<account>/` |
| Wrong PINs | Slowed down like passwords |
| Restart, or 5 minutes without use | Folder closed |
| Library first paint with 50,000 files | No slower than before |
| Go tests, Windows and Linux; web tests | All pass |

## Left out

- Encryption on disk. Thumbnails of locked files stay in the data folder like any other.
- Bringing Immich's locked photos across. The import still leaves them out; they could go to the importing admin's
  locked folder later.
- A trash for locked files.
