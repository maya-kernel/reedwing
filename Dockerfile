FROM golang:1.27-alpine AS build
WORKDIR /source
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /reedwing ./cmd/reedwing

FROM denoland/deno:bin AS deno

FROM python:3.13-slim
ARG YTDLP_VERSION=2026.12.12
# yt-dlp runs YouTube's player script with Deno.
COPY --from=deno /deno /usr/local/bin/deno
RUN pip install --no-cache-dir "yt-dlp[default]==${YTDLP_VERSION}" \
    && useradd --create-home --uid 10001 reedwing \
    && install --directory --owner=reedwing --group=reedwing /data
COPY --from=build /reedwing /usr/local/bin/reedwing

USER reedwing
ENV REEDWING_ADDRESS=0.0.0.0:4680 REEDWING_ADMIN_ADDRESS=0.0.0.0:4681 REEDWING_DATA=/data
VOLUME /data
EXPOSE 4680 4681
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --start-interval=1s \
  CMD ["python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:4680/health', timeout=3)"]
CMD ["reedwing"]
