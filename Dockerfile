# Storedit in one small container: the app, ffmpeg and the drivers for your graphics card.
# The choices are in compose.yaml.

FROM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web ./
RUN npm run build

FROM golang:1.27-alpine AS app
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY web/*.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /storedit ./cmd/storedit

FROM alpine:3.25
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
ENV STOREDIT_ADDR=0.0.0.0:8420 STOREDIT_MEDIA=/media STOREDIT_DATA=/data STOREDIT_USER=1000:1000
EXPOSE 8420
VOLUME /data
HEALTHCHECK --interval=1m --timeout=5s --start-period=30s --start-interval=2s CMD wget -qO /dev/null http://127.0.0.1:8420/api/session
ENTRYPOINT ["storedit"]
