# Benchmarks

How the comparison in the [README](../README.md#compared-with-immich) was measured, on 20 December 2026.

## Setup

- A Linux virtual machine with 8 processor cores and 8 GB of memory, running Docker. No graphics card was passed in, so
  both apps used the processor only.
- 300 JPEG photos of 4000 × 3000 pixels, about 3.7 MB each (1.1 GB in all), made with ffmpeg's `testsrc2` with noise
  added so they compress like real photos.
- Each app ran alone, started from empty, with the photos mounted read-only.

**Storedit** ran its own image built from this repository with AMD and Intel drivers (`GPU: amd intel`), with the
photos as its media folder.

**Immich 4.0.0** ran its official Docker Compose setup: `immich-server`, `immich-machine-learning`, its PostgreSQL image
with VectorChord, and Valkey. The photos were added as an external library and scanned through the API, with every job
left at its default.

## Measurements

| | Storedit | Immich 4.0 | How |
| --- | --- | --- | --- |
| Download | 162 MB | 1.14 GB | Compressed size of the image layers for linux/amd64. Immich: server 651 MB, machine learning 266 MB, PostgreSQL 172 MB, Valkey 50 MB |
| Memory after starting | 8 MB | 1.8 GB | `docker stats`, summed over the containers, about 20 seconds after starting |
| Memory when idle after the import | 16 MB | 2.5 GB | `docker stats` once all work had finished |
| Thumbnails for 300 photos | 73 s | 349 s | Storedit: the time it logs for making thumbnails. Immich: from starting the library scan until the library, metadata and thumbnail queues were empty |
| All work done | 73 s | 397 s | Immich: until every queue was empty, including smart search, faces and text recognition |

Immich's machine learning runs at the same time as its thumbnails and takes processor time from them. That is how it
runs by default, and it is part of what it offers in return: face recognition and searching by content and text.

