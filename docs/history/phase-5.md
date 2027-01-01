# Phase 5 results: designs

Measured on 20 December 2026 on the same laptop as [phase 0](phase-0.md) (Intel i5-8350U, 4 cores, 2017), running
Windows 11 and Edge.

The goal was "a thumbnail from three photos and text, then reopen it and change the words". RAW developing and healing
were left out on purpose, and so was HEIC, which belongs with RAW.

## What is there now

- **Layers** of photos, text and six shapes, in one list, top first. Drag to reorder, hide, duplicate, copy and paste.
- **On the picture:** move, size, turn, crop a photo or stretch a shape from its sides, with lines where layers line up.
- **Edges:** square, rounded or an ellipse, soft edges, and a fade towards one side. Shapes have a fill and an outline.
- **Colour, light and filters** on photos, the same as in quick edits and the video studio.
- **Text** with the studio's fonts, box, outline and shadow.
- **Sizes** for thumbnails, posts, stories, banners, pins and A4, or any up to 8000 pixels, and a see-through background.
- **Saving by itself**, in the same table as video projects, with the same guard against an older window overwriting it.
- **Save picture** as JPEG, PNG or WebP, from half the size up to three times, into the library or as a download.

## How it works

- A design is a short JSON list of layers. Places and sizes are parts of the design, so changing its size keeps the layout.
- **The screen and the saved picture use the same drawing code**, `studio/stage.ts`, which the video studio uses too. Masks,
  shapes and outlines are worked out per pixel by the graphics card, so edges stay sharp at any size.
- The screen shows 1920-pixel copies of photos. The saved picture reads the originals, with your quick edits, shrunk
  only to the size they appear at.
- The finished picture goes to the server as a file. The server checks it is a picture and puts it in `Designs`.

## Checked

| What | Result |
| --- | --- |
| The goal, through the screen: three photos, a title and a shape, cropped and rounded, saved, reopened, words changed | Works, every change kept |
| Saved picture against the screen, same size | 2.2 of 255 apart on average, about what JPEG adds |
| Saving a 1280 × 720 picture into the library | 0.2 to 0.5 seconds |
| Script for designs, loaded only when one opens | 12 KB compressed; the library's own script did not grow |
| Go tests, Windows and Linux; web tests | All pass |

## Found and fixed while testing

- Photos that had to be shrunk for the saved picture came out as one flat colour: the size was read after the picture was
  let go. Caught by comparing the saved picture with the screen.
- Two older tests still saved files through the OpenReel address removed in phase 4. They now use the designs address.

## Not there yet

- RAW files, healing and HEIC.
- Templates, brand colours, and one design resized to many formats at once: a later phase.
- Undo starts fresh each time a design is opened.
