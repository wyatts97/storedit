# Phase 6 plan: backing up a phone

Planned on 20 December 2026. Nothing here is built yet; this page becomes the results once it is.

The goal is "pick a phone's whole camera roll, lose the connection halfway, and finish later without sending anything
twice or keeping a changed copy". It is about the installable web app. Automatic backup in the background needs the
phone app on the roadmap, and step 4 prepares for it.

## What is there already

Uploads already carry on where they stopped, which is most of what [tus](https://tus.io) offers:

| tus | Storedit |
| --- | --- |
| `POST` makes an upload | `POST /api/uploads {name, size, modified}` answers `{id, offset}` |
| `PATCH` with `Upload-Offset` | `PATCH /api/uploads/{id}?at=offset`, in 16 MB pieces, three files at once |
| `409` when the offset is wrong | `409 {offset}` |
| `HEAD` asks how far it got | The same `POST` again answers the saved offset |
| Expiration | Unfinished uploads are kept for 7 days, even over a restart |
| Termination | `DELETE /api/uploads/{id}` |
| Locking | A second piece for the same file waits with `423` |

A finished upload is compared byte for byte with files of the same size, so a copy is not kept twice. The screen stays
on while files are sending.

So the web app does not need tus or a tus library. tus-js-client would add a dependency and recognise a file by its
name, size and date, which is the part that goes wrong on an iPhone.

## What gets in the way

**An iPhone's photo picker does not give the original file.** WebKit's bug list reports that Safari on iOS:

- turns HEIC photos into JPEG, into the first type in the page's `accept` list, and Storedit lists JPEG first
  ([267277](https://bugs.webkit.org/show_bug.cgi?id=267277), [292350](https://bugs.webkit.org/show_bug.cgi?id=292350))
- may leave the date taken and other EXIF out of that JPEG ([207088](https://bugs.webkit.org/show_bug.cgi?id=207088))
- gives the moment of picking as the file's date ([232561](https://bugs.webkit.org/show_bug.cgi?id=232561))

So the backup is not the original, and the same photo never matches a copy brought in from Immich. Worse, an upload is
found again by name, size and date, and the date changes every time the photos are picked. A 2 GB video that broke off
starts again from nothing.

**A web app stops when it is not on screen.** On an iPhone it stops within seconds, and there is no background sync or
background fetch. Chrome on Android has background fetch, but it takes every request up front with no fixed order,
which does not suit pieces sent in turn. Phase 6 does not use it.

**A large camera roll is picked again as a whole.** After the app is closed, the browser has forgotten the files.
Carrying on one file at a time is not enough when 3,000 were picked; the app has to find the 412 still missing quickly.

## The plan

### 1. Find out what phones send

Before building anything, check on an iPhone in Safari, an iPhone with Storedit on the home screen, and Android in
Chrome. For each of a HEIC photo, a JPEG, an HEVC video, a Live Photo and a screenshot, note the name, size, type and
date the page gets, whether the bytes match the original, and whether the date taken is still inside.

Then try `accept` with HEIC and HEIF first, and with only `image/*,video/*`, and keep whichever gives originals.

### 2. On the server

- **Recognise a file by what is in it.** An upload is found again by its size and a SHA-256 of its first and last 1 MB,
  instead of its date. The date still goes along, only for filing when the file has no date taken.
- **Ask what is already there.** `POST /api/uploads/have` takes a list of sizes and samples and answers which are already
  in the library or partly sent, with the offset. The server looks only at files of the same size and reads their first
  and last 1 MB. Samples are kept in the `files` table once worked out, so the second backup is quicker than the first.
  The byte for byte comparison at the end stays, so a matching sample never stands in for the file.
- **Check the whole file.** The phone and the server each work out the SHA-256 of the whole file as it goes, and the last
  piece carries the phone's. If they differ, the upload is thrown away and sent again. After a restart the server reads
  what it already has to catch up. This catches a file that changed while it was sent; the connection itself is already
  checked by https.

### 3. In the web app

- **A Backup screen**, apart from the upload button. Pick photos and videos; the app works out samples, asks the server
  what it has, and sends only the rest. It says how many were already there.
- **A list that survives closing the app**, in IndexedDB: names, sizes, samples and how far each got, not the files.
  Opening the app again says "412 of 3,000 left, pick them again", and picking everything again skips the rest in
  seconds.
- **Plain words about staying open.** The screen says the phone has to stay on Storedit, and why.
- **A service worker** that keeps the app's own files for opening without a connection and for updates.
- **Share to Storedit on Android**, through the share target in the manifest, so photos can be sent from the gallery.
  iPhones do not offer this to web apps.
- **Try a folder on Android.** Chrome on Android has the file system access API from version 132. If its folder picker
  works there, "back up DCIM/Camera" could look for new files each time without picking. Try it on a folder of 10,000
  photos before relying on it; there are reports of Chrome freezing on large folders.

Whole-file checks need SHA-256 worked out in steps, which the browser's own crypto cannot do. That means one small
library, such as `@noble/hashes`, loaded only by the Backup screen.

### 4. Ready for the phone app

Only a phone app can back up in the background and read originals, HEIC and Live Photos included: PhotoKit and
background URLSession on an iPhone, WorkManager on Android. The tus clients for both (TUSKit and tus-android-client)
already do that. When the phone app starts, the server answers tus 1.0 as well, with creation, checksum, termination and
expiration, on top of the same `uploads` table and the same last step that files and compares uploads. Written by hand
in about 200 lines rather than with tusd, which brings its own storage, locking and hooks.

## Checks for the results

| What | Wanted |
| --- | --- |
| The goal: 3,000 photos and 20 videos from a phone, the app closed halfway, picked again | Finishes; nothing sent twice; every file matches the phone's |
| Asking about 3,000 files already in a 50,000-file library | Under 5 seconds on the Debian mini PC |
| Samples for 3,000 photos on a mid-range phone | Under 30 seconds |
| A 2 GB video cut off at 1.5 GB, app closed, picked again | Carries on from 1.5 GB |
| A file changed while sending | Thrown away and sent again |
| An iPhone HEIC photo | Arrives as HEIC with its date taken, or the page says why not |
| Script for the Backup screen, loaded only when opened | The library's first load does not grow |
| Go tests, Windows and Linux; web tests | All pass |

## Left out

- Backing up in the background, and new photos sent without opening the app: the phone app.
- Live Photos as a pair of photo and video: the iPhone picker gives only the photo.
- Over plain http on a home network there is no service worker and the screen cannot be kept on. Use https, as
  [Install](install.md) describes.
- Design templates, brand colours, and one design in many sizes move to a later phase.
