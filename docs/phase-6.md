# Phase 6 results: backing up a phone

Built and checked on 20 December 2026 on Windows 11, in Edge with a phone-sized window, against a Storedit on the same
computer. Not yet tried on a real phone: see [Not tested](#not-tested).

The goal was "pick a phone's whole camera roll, lose the connection halfway, and finish later without sending anything
twice or keeping a changed copy". It is the installable web app. Backing up by itself in the background still needs the
phone app on the roadmap; the server is ready for one (see [Next](#next)).

## What is there now

- **Back up**, in More on a phone and in Settings on a computer. Choose photos and videos; Storedit checks which it has
  already and sends only the rest. It says how many are left, and how many were already there.
- **Carrying on.** Choose the same photos again after an interruption: files that arrived are skipped in seconds, and
  one that was halfway carries on from where it stopped, even under another name or date.
- **Each file checked.** Once a file has all arrived, the server compares its SHA-256 with the phone's. A file that changed
  on the way is thrown away and sent again.
- **The last backup is remembered** on the phone: the Backup window says when it was and how many were left.
- **Share to Storedit** from the gallery or any app on Android, once Storedit is on the home screen.
- **The app opens from the phone's own copy** of its files, and opens at all while the server cannot be reached.
- **HEIC photos can be uploaded from the browser.** Before, the page refused them before sending, although the server
  takes them.

## How it works

- **A sample** is the SHA-256 of a file's first and last 64 KB, or of all of it when it is smaller. The same size and
  sample is taken as the same file. A phone works samples out for everything it picked, then asks
  `POST /api/uploads/have` in batches of 1,000. The server reads samples only of library files of the same sizes, once,
  and keeps them with the date the file had, so the next backup reads nothing.
- **An unfinished upload is found again by its sample**, not by its name and date, which an iPhone changes on every pick.
  Pages from before this phase still send names and dates, and those still work. Database version 6 keeps uploads that
  were partly sent before the update.
- **The whole-file sum** is worked out on both sides as pieces arrive. The server keeps how far its sum got beside the
  partial file (`.partial/<id>.sum`), so a restart reads the file again only if that was lost. The phone keeps its sum in
  a worker and finishes it on a copy just before the last piece, so a broken piece costs nothing to sum again.
- **Hashing runs in a worker** (`hash.worker.ts`, with [@noble/hashes](https://github.com/paulmillr/noble-hashes)), so a
  phone stays smooth while thousands of files are checked, and it works over plain http, where the browser's own crypto
  is missing. One worker samples and another sums, so checking a camera roll never waits behind a large video.
- **The service worker** (`web/sw.js`) keeps the page, its first script and styles, and the font, under a version taken
  from their names. It asks the server first for the page, so a new version shows at once, and never keeps anything from
  `/api`. Shared files wait in IndexedDB until the page takes them, and are forgotten once uploaded.
- **The backup's progress** is kept in IndexedDB: when it started, how many there were, and which are left, by size and
  sample. Not the files: a browser forgets those when the page closes, which is why they are picked again.

## Checked

| What | Result |
| --- | --- |
| Five picked: a library photo under a new name and date, the same photo again, three new photos; and a text file | "3 files to send"; the text file left out; the library photo found by its contents |
| Sending them | All three arrived, each with the whole-file sum, filed by date |
| A 48 MB video, the first 16 MB sent, the page reloaded, then picked again as "trip video.mp4" with today's date | Carried on at 16 MB; the sums agreed; filed under its first date |
| The last backup after a reload | Shown from IndexedDB |
| A photo shared through the service worker, then `/?shared` | Uploaded, removed from IndexedDB, the address tidied |
| The service worker on `localhost` | Active, in charge of the page, four files kept |
| A file that changes on the way; a lost or broken server sum; a stale library sample; 2,001 at once; a bad sample | Sent again; worked out again; read again; refused; refused (Go tests) |
| The page and the server give the same sample | The same files checked on both sides |
| Uploads partly sent before database version 6 | Still found |
| Hashing in the first script the library loads | None: it is in the worker, 7 KB |
| Go tests, Windows; web tests | All pass |

## Found and fixed while building

- HEIC photos chosen in the browser were refused by the page before sending, though the server takes them.
- The test that opens a database from phase 2 had to learn the columns of version 6.

## Not tested

- **On a real phone.** Above all: what an iPhone's picker gives. WebKit's bug list says Safari on iOS turns HEIC into
  JPEG, into the first type in the `accept` list, may leave the date taken out, and gives the moment of picking as the
  file's date ([267277](https://bugs.webkit.org/show_bug.cgi?id=267277),
  [292350](https://bugs.webkit.org/show_bug.cgi?id=292350), [207088](https://bugs.webkit.org/show_bug.cgi?id=207088),
  [232561](https://bugs.webkit.org/show_bug.cgi?id=232561)). Samples make a backup carry on whatever the date, but if
  Safari converts, the backup is a copy, not the original. The `accept` list is unchanged until that is tried.
  Since tried on an iPhone 14 Pro: with Format set to Current in the picker's Options, over 100 files, more than 6 GB,
  were handed over in seconds. With the other formats it took so long that it seemed stuck. Not yet checked: whether
  the files that arrive are the originals byte for byte, with the date taken.
- Sharing from a real Android gallery, and how long Android keeps a large shared video.
- Thousands of files: how long samples take on a mid-range phone, and asking about 3,000 files against a 50,000-file
  library on the Debian mini PC.
- Linux.

## Left out

- Backing up in the background, and new photos sent without opening the app.
- Live Photos as a photo and a video: the iPhone picker gives only the photo.
- Background fetch on Android: it takes every request at once with no order, which does not suit pieces sent in turn.
- Picking a whole folder on Android with the file system access API. Worth trying on a large camera roll later.

## Next

The phone app. Only it can back up in the background and read originals, HEIC and Live Photos included. The tus clients
for iPhone and Android (TUSKit and tus-android-client) already do that, so the server would answer tus 1.0 as well, with
creation, checksum, termination and expiration, on top of the same uploads, samples and sums.
