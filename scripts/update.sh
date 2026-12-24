#!/bin/sh
# Installs the newest yt-dlp, or the version given. Keeps it only if a test song plays.
set -eu
cd "$(dirname "$0")/.."

version="${1:-}"
if [ -z "$version" ]; then
  version=$(docker compose run --rm --no-deps -T reedwing pip index versions yt-dlp 2>/dev/null \
    | sed -n 's/^yt-dlp (\(.*\))$/\1/p')
fi
if [ -z "$version" ]; then
  echo "Could not find the newest yt-dlp. Check your internet connection." >&2
  exit 1
fi

echo "Trying yt-dlp $version..."
docker tag reedwing:local reedwing:previous
if YTDLP_VERSION="$version" docker compose build --quiet reedwing \
  && docker compose run --rm --no-deps -T reedwing reedwing check; then
  touch .env
  grep -v '^YTDLP_VERSION=' .env > .env.new || true
  echo "YTDLP_VERSION=$version" >> .env.new
  mv .env.new .env
  docker compose up -d
  echo "Reedwing now uses yt-dlp $version."
else
  docker tag reedwing:previous reedwing:local
  echo "yt-dlp $version doesn't work, so nothing was changed." >&2
  exit 1
fi
