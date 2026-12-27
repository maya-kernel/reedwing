FROM golang:1.27-alpine AS build
WORKDIR /source
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /reedwing ./cmd/reedwing

# Lavalink and yt-cipher each run in their own container, started by Reedwing's keeper. It
# switches to newer versions that the admin page adds. INCLUDED_ is what the image has.
FROM ghcr.io/lavalink-devs/lavalink:4.3.0-alpine AS lavalink
# Its folder gets the same rights as the file.
ADD --chmod=755 --checksum=sha256:dd4b3bce50dbc7582c80776bad47bad87bef1dc683c69d66ab4a084aa3006238 \
  https://github.com/lavalink-devs/youtube-source/releases/download/1.18.2/youtube-plugin-1.18.2.jar \
  /opt/youtube-plugin/
COPY --from=build /reedwing /usr/local/bin/reedwing
ENV REEDWING_PROGRAMS=/programs INCLUDED_LAVALINK=4.3.0 INCLUDED_YOUTUBE_PLUGIN=1.18.2
ENTRYPOINT ["reedwing", "keep", "lavalink"]

FROM ghcr.io/kikkia/yt-cipher@sha256:bef6d041063d0da879ddb8729ff7f66a3354e4d1eada6188613a0bb7ecd2e7ac AS cipher
COPY --from=build /reedwing /usr/local/bin/reedwing
# When it was built.
ENV REEDWING_PROGRAMS=/programs INCLUDED_YT_CIPHER=20261215.060650
ENTRYPOINT ["reedwing", "keep", "yt-cipher"]

FROM denoland/deno:bin AS deno

# Only runs when the host sets up a Cloudflare Tunnel on the admin page.
FROM cloudflare/cloudflared:2026.12.2@sha256:1984c699f48667554b8249e4f4953bf3d217ec20a9f6974a3770fb79712087e4 AS cloudflared

FROM python:3.13-slim
ARG YTDLP_VERSION=2026.12.12
# yt-dlp runs YouTube's player script with Deno.
COPY --from=deno /deno /usr/local/bin/deno
COPY --from=cloudflared /usr/local/bin/cloudflared /usr/local/bin/cloudflared
RUN pip install --no-cache-dir "yt-dlp[default]==${YTDLP_VERSION}" \
    && useradd --create-home --uid 10001 reedwing \
    && install --directory --owner=reedwing --group=reedwing /data /programs
COPY --from=build /reedwing /usr/local/bin/reedwing

USER reedwing
ENV REEDWING_ADDRESS=0.0.0.0:26800 REEDWING_DATA=/data REEDWING_PROGRAMS=/programs
VOLUME /data
EXPOSE 26800
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --start-interval=1s \
  CMD ["python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:26800/health', timeout=3)"]
CMD ["reedwing"]
