FROM golang:1.27-alpine AS build
WORKDIR /source
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /reedwing ./cmd/reedwing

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
    && install --directory --owner=reedwing --group=reedwing /data
COPY --from=build /reedwing /usr/local/bin/reedwing

USER reedwing
ENV REEDWING_ADDRESS=0.0.0.0:26800 REEDWING_DATA=/data
VOLUME /data
EXPOSE 26800
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --start-interval=1s \
  CMD ["python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:26800/health', timeout=3)"]
CMD ["reedwing"]
