# Storedit in one small container: the app, ffmpeg and the drivers for your graphics card.
# The choices are in compose.example.yaml.

FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS app
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY web/*.go web/
COPY --from=web /src/web/dist web/dist
ARG TARGETOS TARGETARCH VERSION=""
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /storedit ./cmd/storedit

# For NVIDIA cards, with "target: nvidia". Their drivers come from the computer it runs on,
# and only work on a system like Debian. Debian 13 (trixie) has ffmpeg 7.1, which cannot read the
# HEIC photos of phones, so this is the one after it.
FROM debian:forky-slim AS nvidia
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg ca-certificates tzdata wget && rm -rf /var/lib/apt/lists/*
COPY --from=app /storedit /usr/local/bin/storedit
COPY LICENSE /usr/share/licenses/storedit/
COPY --from=web /src/web/dist/licences.txt /usr/share/licenses/storedit/
LABEL org.opencontainers.image.source=https://github.com/wyatts97/storedit org.opencontainers.image.licenses=AGPL-3.0-only
ENV STOREDIT_ADDR=0.0.0.0:8420 STOREDIT_MEDIA=/media STOREDIT_DATA=/data STOREDIT_USER=1000:1000
ENV NVIDIA_VISIBLE_DEVICES=all NVIDIA_DRIVER_CAPABILITIES=compute,video,utility
EXPOSE 8420
VOLUME /data
HEALTHCHECK --interval=1m --timeout=5s --start-period=30s --start-interval=2s CMD wget -qO /dev/null http://127.0.0.1:8420/api/session
ENTRYPOINT ["storedit"]

# For all others. This one is made when no target is asked for.
FROM alpine:3.25 AS storedit
ARG GPU="amd intel"
RUN set -e; add=ffmpeg; \
  for g in $GPU; do case "$g" in \
    amd) add="$add mesa-va-gallium" ;; \
    intel) [ "$(apk --print-arch)" != x86_64 ] || add="$add intel-media-driver" ;; \
    none) ;; \
    *) echo "GPU can be amd, intel or none, not $g"; exit 1 ;; \
  esac; done; \
  apk add --no-cache $add
COPY --from=app /storedit /usr/local/bin/storedit
COPY LICENSE /usr/share/licenses/storedit/
COPY --from=web /src/web/dist/licences.txt /usr/share/licenses/storedit/
LABEL org.opencontainers.image.source=https://github.com/wyatts97/storedit org.opencontainers.image.licenses=AGPL-3.0-only
ENV STOREDIT_ADDR=0.0.0.0:8420 STOREDIT_MEDIA=/media STOREDIT_DATA=/data STOREDIT_USER=1000:1000
EXPOSE 8420
VOLUME /data
HEALTHCHECK --interval=1m --timeout=5s --start-period=30s --start-interval=2s CMD wget -qO /dev/null http://127.0.0.1:8420/api/session
ENTRYPOINT ["storedit"]
