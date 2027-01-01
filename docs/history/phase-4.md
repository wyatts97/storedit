# Phase 4 results: the video studio

Measured on 20 December 2026 on the same laptop as [phase 0](phase-0.md) (Intel i5-8350U, 4 cores, 2017), running
Windows 11 and Edge.

The goal was "a one-minute vertical video with music and titles, start to end". The studio is now part of Storedit itself.
OpenReel, the editor used before it, has been removed. Projects made in it stay in the database but no longer open. The
videos it exported are still in the library.

## What is there now

- **Timeline** with any number of tracks for video, photos, text and sound. Drag, trim, split, snap, copy, undo.
- **Library, music and text** beside it, to drag onto the timeline.
- **Changes on the picture itself:** move, size and turn, with lines that show the middle.
- **Filters, light and colour** as in quick edits, opacity, speed, volume, fades and four transitions.
- **Four formats**, wide, tall, square and portrait, taken from the first file. 24 to 60 frames a second.
- **Saving by itself.** A project that is open in two windows is not overwritten by the older one.
- **Export on the server**, in the same queue as conversions, up to 4K, in H.264 or HEVC.

## How it works

- **The preview** is drawn by the graphics card from ordinary video players that are kept in step with one clock. It needs
  no https.
- **The export** is made by ffmpeg from the originals, in parts that begin where clips do, so that long projects do not
  open too many files at once. Both follow the same rules: `project.ts` in the browser and `timeline.go` on the server.
- **Words** are drawn by the browser and sent as pictures, so the server needs no fonts.
- **Lighter copies** are 720p with a complete picture every half second, so jumping around is quick.

## Does the export look like the preview?

A 10.7-second project with three layers, rotation, transparency, filters, text, changed speed, fades and all four
transitions was compared at 16 moments. Every moment showed the same frame, and colours were 1.3 to 2.6 steps of 255
apart on average, most of it along sharp edges. Loudness was compared at 73 moments and was never more than 0.0013 off,
on a scale where 1 is full.

## Speed

| Measure | Result |
| --- | --- |
| Playing three video layers with a transition, text and music | 60 frames a second, none late |
| Playing a project with 400 clips on four tracks | 60 frames a second, longest wait 21 ms |
| Dragging one of 400 clips | 57 frames a second, longest wait 75 ms |
| Jumping to another moment | 13 to 32 ms |
| A one-minute vertical video, 1080 × 1920, with two clips, a title and music, made on Intel graphics | 32 s |
| A 10.7-second project with three layers and four transitions at 1080p | 12 s |
| Lighter copy of a 12-second 4K HEVC video | 10 s |
| First paint of the library with 50,000 files, after these changes | 0.15 to 0.16 s cached, 0.22 to 0.30 s uncached |
| The studio, loaded when first opened | 27 KB of script and 4 KB of styles, compressed. The library's first load has not grown |

## Left out, or not tested

- Keyframes, captions from speech, several cameras, masks, 3D, plugins and AI tools.
- A project of only text cannot be exported. Add a photo, video or sound.
- Text is drawn with six fonts that come with Storedit. Letters they lack, such as Chinese, use a font of the computer.
- Edited videos show one repeated picture on the timeline instead of their frames.
- Not tested: AMD graphics, Firefox, Safari, and a tablet with touch.
