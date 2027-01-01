# Phase 1 results

Measured on 20 December 2026 on the same laptop as [phase 0](phase-0.md) (Intel i5-8350U, 4 cores, 2017), running
Windows 11.

The goal was "50,000 files scroll smoothly, and no original file has changed". Both hold.

## What is there now

- Accounts, with a setup code for the first one. Admins manage people; everyone shares one library.
- Uploads by button or by dropping files and folders, in pieces of 16 MB that carry on after a broken connection.
- Albums, tags, favourites, and a trash with undo. Search also finds tags.
- A full-screen viewer with zoom, arrow keys and swiping, and videos that play when the mouse rests on them.
- Thumbnails made ahead of time in the background.
- Installable on a phone's home screen, over https.

## Speed

| Measure | Result |
| --- | --- |
| First paint, 50,000 files, page not in the browser's cache | 0.19 to 0.24 s |
| First paint, 50,000 files, page in the cache | 0.16 to 0.19 s |
| Steady scrolling, 5 s, first time | 268 frames, 11 late, the worst 221 ms |
| Steady scrolling, 5 s, second time | 60 frames a second, none late |
| Very fast scrolling, 4 s, second time | 60 frames a second, none late |
| Decoding a 1.3 MB photo for its thumbnail | 68 to 77 ms, was 157 to 191 ms |
| Upload on the same computer | about 75 MB a second |
| Interface, compressed | 112 KB of script and 13 KB of styles, the rest only when needed |

Scrolling was timed in headless Edge while thumbnails were still being made in the background, so this is the harder
case. Thumbnail decoding is faster because photos are now read at an eighth, a quarter or half size
(`internal/jpegscale`).

## What was checked

- Every address under `/api` refuses people who are not signed in, apart from signing in and setting up. A test goes
  through the whole list, so a new address cannot be forgotten.
- The server was stopped in the middle of a 400 MB upload and started again. The upload carried on from 68 MB, and the
  stored file is identical to the original.
- "Delete forever" on four uploads and one file from the media folder deleted the four and left the one.
- The 51 files in the test media folder have the same fingerprints (SHA-256) before and after.
- Two databases from phase 0 opened with their projects and files in place.
- All server tests pass on Windows and on Linux. The photo decoder was given damaged files for 20 seconds without a crash.

## How it behaves

- **Trash only hides files.** "Delete forever" works on files that were uploaded or made in the studio. Files in the
  media folder are never deleted by Storedit.
- **Uploads are kept apart** from the media folder, by year and month, in the uploads folder. A file that is already in
  the library is not stored twice.
- **A moved or renamed file keeps its tags and albums**, as long as its size and date are the same and there is only one
  such file. The details of a missing file are kept for 90 days in case it returns.
- **Ten wrong passwords from one address** mean a wait of up to ten minutes.

## Not done or not tested

- HEIC photos from iPhones are not supported. iPhones usually turn them into JPEG when uploading from the browser.
- Finished studio videos are still sent in one request, so Cloudflare's 100 MB limit applies to them, but not to uploads.
- Not tried on a real phone, a real NAS, Firefox or Safari. Phone screens were checked at phone size in a desktop browser.
- The sample proxy settings, now in [Install](../install.md#open-it-from-another-computer), have not been run in Caddy, nginx or cloudflared.

## The new look, 20 December 2026

After phase 1 the interface moved from coss ui and Tailwind to [Ark UI](https://ark-ui.com), in the "Darkroom" look with
an opened file laid out like "Edit bay". Dark is the default; Settings also has light, and the same as the device.

- A click opens a file. The circle in a picture's corner, Ctrl, Shift, the space bar or holding a finger selects it.
- Folders are now a tree with their subfolders, and the dates down the side jump to a month or year.
- **Edit** opens up to 50 selected files in the studio as one new project.

| Measured again the same way | |
| --- | --- |
| First paint, 50,000 files, page not in the browser's cache | 0.19 to 0.23 s |
| First paint, 50,000 files, page in the cache | 0.12 to 0.16 s |
| Steady scrolling, 5 s, first time | 293 frames, 4 late, the worst 87 ms |
| Steady and very fast scrolling, second time | 60 frames a second, none late |
| Interface, compressed | 97 KB of script and 7 KB of styles, the rest only when needed |
