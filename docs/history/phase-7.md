# Phase 7 results: a locked album

Built and checked on 22 December 2026 on Windows 11, in the Claude app's browser at desktop and phone sizes. Not yet tried
on a real phone: see [Not tested](#not-tested).

The goal was "lock a few photos with a PIN, and no other account can tell they are there". How to use it is in the
[guide](../guide.md#locked-album).

## The choices

- **A lock in the app, not encryption.** Files stay ordinary files on the server's disk. Anyone who can read that disk, or
  use the server's command line, can still get to them; the app says so when you choose a PIN. A forgotten PIN loses
  nothing. Encrypting would make video playback, edits and conversions far harder, and a lost PIN would lose the files.
- **Each account has its own**, with a PIN of 4 digits. Nobody else sees what one person locked, admins included.
- **Locked files move into Storedit's own folder**, so a NAS share or another app reading the media folder does not show
  them. In sandboxed mode Storedit never changes the media folder, so files there stay and are only hidden in the app.
- **Anyone may lock a file from the library**, but only admins may delete it for good from there, as it was everyone's.

## How it works

### Keeping the files

- Database version 13 adds `locked` (the owner's account, or 0) and `back` (the folder it came from) to `files`, `pin` to
  `users`, kept like a password with Argon2id, and `locked` to `uploads`.
- A locked file also gets a bit in `files.hidden`. Everything that asks for files that are not hidden leaves it out, with no
  change of its own.
- Files move to `.locked/<account>/<number>/` in the uploads folder. The number of the file stays the same, so its edits,
  albums and tags wait for it. Moving happens after the answer, and one that was cut off is finished later.
- Copies, the originals that compressing replaced, and the moving part of a live photo go along.
- After going back to an older copy of the database, the next scan finds the files in `.locked` again and keeps them locked.

### Opening the album

- Which sessions have it open is kept in memory, so a restart closes every locked album. It closes after 5 minutes without
  use, and the page also closes it when it is hidden.
- After 5 wrong PINs the next try has to wait: 1 minute, 2, 4 and so on, up to an hour. This is counted for each person, not
  for each address, as 10,000 PINs are few.
- `storedit -reset-pin NAME` takes a forgotten PIN off. The people screen cannot, so someone who is admin only in the app
  cannot open another person's album.

### Keeping it out of sight

- Every address with a file number looks the file up with `load`. It answers "not found" for a locked file, unless it is the
  asker's and their album is open. Not "forbidden", which would say it exists.
- Lists of numbers that people send, for a zip, a link, an album and so on, go through `only`, which drops locked files.
- Someone else who uploads the same photo gets it as a file of their own, and is not told it was there.
- Others see "A locked file" in the list of what is being made, without a name or picture.
- Pictures and lists of locked files are sent with `no-store`, so the browser does not keep them.

## Checked

| What | Result |
| --- | --- |
| Every address with a file number, asked by an admin, by someone else with their own album open, and by its owner while closed | Not found, each one. The test reads the server's own list of addresses, so new ones are checked too |
| Library, trash, search, albums, tags, favourites, links, duplicates, the studio, zips and conversions, as another account | No sign of a locked file |
| Another account uploads the same photo | Kept as their own file |
| Lock and take out again | Same number, date, edit, tags and albums, back in its folder |
| Live mode and uploads | Moved into `.locked` |
| Sandboxed: a file from the media folder | Stays in place, hidden in the app |
| Wrong PINs | Refused, then made to wait |
| 5 minutes without use, Lock, and hiding the page with a video open | Closed, nothing left on the screen, and the server answers "not found" again |
| A photo picker that hides the page | The album stays open |
| Uploading two new photos and one the library had | All three in the album, the third moved out of the library |
| Going back to a database copy from before locking | Found and locked again |
| Removing an account that has locked files | Asked first, then deleted |
| 1,280, 393 and 320 pixels wide, dark and light | Everything fits |
| Go tests, Windows; web tests | All pass |

## Not tested

- A real iPhone or Android phone: the number keyboard, the photo picker with the album open, and closing when the app goes
  to the background. All were only imitated in a browser on a computer.
- Linux and Docker.
- How fast the library opens with 50,000 files. Nothing was added to what it asks for but one column.

## Left out

- Encryption on disk. Thumbnails of locked files stay in the data folder like any other.
- Bringing Immich's locked photos across. The import still leaves them out.
- A trash for locked files, and albums inside the locked album.
