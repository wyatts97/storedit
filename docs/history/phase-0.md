# Phase 0 results

Measured on 19 December 2026 on a laptop with an Intel i5-8350U (4 cores, 2017) and Intel UHD 620 graphics.
Linux numbers are from Ubuntu 24.04 in WSL2, so a real server or NAS will differ, above all with hard disks.
The test library is 50,000 generated files (47,500 small photos, 2,500 short videos).

| Question | Result |
| --- | --- |
| Can OpenReel open a library file and save the project to the server? | Yes |
| Can 50,000 files be scanned and scrolled quickly? | Yes |
| Does an export match its preview? | Yes, on all 8 frames compared |

**Decision: go ahead with OpenReel for the studio, kept at one fixed version.**

## Library

| Measure | Result |
| --- | --- |
| First scan on Linux, disk cache cleared | 4.8 to 5.9 s |
| Rescan with nothing changed | about 0.25 s |
| Whole library sent to the browser | 498 KB |
| Steady scrolling, 5 s | 60 frames a second, none late |
| Very fast scrolling, 4 s | 60 frames a second, one frame of 239 took 50 ms |
| Search, typing to result | 0.2 to 0.3 s, of which 80 ms is a deliberate pause |
| Jump to pictures never seen before | 0.6 to 0.9 s to fill the window |
| Jump to pictures seen before | 0.1 s |
| Thumbnail of a 4000 px photo | 160 ms alone, 61 ms each when many are made at once |

What made the difference: reading only the start of each file, saving 100 rows per database statement
(16.6 s became about 5 s), and sending the library as columns so the browser can lay it out once.

## Studio

- A 1080p clip opened from the server in about 3 seconds. A 400 MB 4K clip took 5.8 seconds on the same computer.
- A split, a ripple delete, a resize with rotation and a title all came back the same after a reload.
- 4 seconds of 1080p exported in 3.5 seconds.
- Compared with the exported video, each preview frame scored 0.983 to 0.987 (SSIM, 1 is identical) against its own
  frame, and 0.955 at most against the frames beside it. So timing is exact.
- Empty areas are near-black (10, 10, 12) in the preview and pure black in the export.
- The export ran 121 frames for a 4.014 second timeline, and its sound was 3 dB quieter than the mono original.
  Both need a look in phase 5.

## What phase 0 turned up

1. **The studio needs https.** Browsers turn off video decoding, encoding and WebGPU on plain http, except on the same
   computer. The library works without it. People bring their own proxy for https; Storedit only needs to be told its public
   address (see [Install](../install.md#open-it-from-another-computer)).
2. **OpenReel reaches out to other sites**, for example to download ffmpeg on import. The server now forbids this for
   the studio, and ffmpeg is served from Storedit. AI and stock-media features that rely on outside sites will not work.
3. **Files are downloaded whole before editing.** Reading them in pieces was tried: OpenReel got through the index, then
   stalled, because many other parts of it need the complete file. For long videos, the likely answer is
   smaller editing copies made by the server, which OpenReel already supports.
4. **Exports are held in memory**, which is fine for short clips. Long ones must be sent to the server in pieces.
5. **OpenReel does not run on phones.** Quick edits (phase 2) have to cover phones.
6. **Thumbnails are the slowest part of the library.** libvips should speed up large photos in phase 1.

## Not tested

Real camera files (HEVC, 10-bit, RAW), Firefox and Safari, a real NAS, several people at once, and long projects.
