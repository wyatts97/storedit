# Phase 2 results: quick edits

Measured on 20 December 2026 on the same laptop as [phase 0](phase-0.md) (Intel i5-8350U, 4 cores, 2017), running
Windows 11.

The goal was "you can undo any edit a month later, and a lossless trim finishes in seconds". Every saved version is kept
without a time limit, and a trim of a 400 MB 4K video takes 1.5 to 2 seconds.

## What is there now

- **Photos:** exposure, contrast, highlights, shadows, warmth, colour, Auto, eight filters with a strength, crop with fixed
  shapes, straighten, turn, mirror, and a button that shows the photo before its colour changes.
- **Videos:** cut the ends or any part, crop, turn, mirror, speed from a quarter to four times, remove the sound, save a
  frame as a photo.
- **Library:** copy light and colour to many photos at once with undo, and join videos in the order you choose.
- **For both:** undo and redo while editing, save as a copy, a list of saved versions with a way back to each and to the
  original, and a question before unsaved changes are lost.

## Speed

| Measure | Result |
| --- | --- |
| Cutting the middle out of a 4K video, 400 MB, 48 s, without encoding | 1.7 s, 1.9 s until it shows |
| Exact cut of 10 s from the same video | 29 s |
| Joining that video with one of another shape, 40 s in all | 2 min |
| Saving an edit of a 12 megapixel photo, then seeing it | 0.1 s, then 0.3 s |
| Pasting an edit on 50 photos | 0.01 s; the pictures follow as they are shown |
| Frames for the cutting bar, first time, the 4K video | 1.2 s |
| First paint with 50,000 files | 0.14 to 0.2 s; 0.31 s for the first load after starting |
| Scrolling 50,000 files | 60 frames a second, 4 late the first time, then none |
| Interface, compressed | 99 KB of script and 9 KB of styles; the editor adds 17 KB when a file is opened |

## How it works

- A saved edit is a short list of changes in the database. The original file is never written.
- Edited photos are drawn from the original whenever they are needed and cached with the thumbnails. A downloaded
  JPEG keeps the date, place and camera details of the original.
- Edited videos are files, in `.edited` inside the uploads folder. They are always made from the original, so quality is
  not lost a little with each edit.
- The browser draws the preview with the graphics card, using the same sums as the server.

## What was checked

- The preview and the saved photo were compared at 300 pixels wide: on average 1.4 of 255 steps apart.
- Cut, turned, cropped, faster, slower, joined and HDR test videos were compared with the frames that should be in them.
- The server was killed while it made a video and started again. The video was made again and every frame plays. The first
  try of this check found a damaged video: the ffmpeg left behind by the killed server wrote into the same file. Each try
  now has a file of its own.
- The 51 files in the test media folder have the same fingerprints (SHA-256) before and after.
- A phase 1 database with 50,000 files was brought up to date in about a second.
- All tests pass on Windows. On Linux all but the video tests ran and passed; that system has no ffmpeg.

## Not done or not tested

- No light or colour changes for videos, apart from the studio.
- Encoding uses only the processor. Graphics cards, making a video fit a size, and converting formats are phase 3.
- A cut without encoding starts up to a few seconds earlier than chosen, depending on the camera. The editor shows where.
- Cutting WebM and MKV videos encodes them again.
- HDR videos lose their HDR when they are encoded again, and keep it when they are only cut.
- Not tried on a real phone, a real NAS, Firefox or Safari. Phone screens were checked at phone size in a desktop browser.
