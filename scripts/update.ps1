# Installs the newest yt-dlp, or the version given. Keeps it only if a test song plays.
param([string]$Version)

Set-Location (Join-Path $PSScriptRoot '..')

if (-not $Version) {
    $found = docker compose run --rm --no-deps -T reedwing pip index versions yt-dlp 2>$null |
        Select-String '^yt-dlp \((.*)\)$'
    if ($found) { $Version = $found.Matches[0].Groups[1].Value }
}
if (-not $Version) {
    Write-Host 'Could not find the newest yt-dlp. Check your internet connection.'
    exit 1
}

Write-Host "Trying yt-dlp $Version..."
docker tag reedwing:local reedwing:previous
$env:YTDLP_VERSION = $Version
docker compose build --quiet reedwing
$works = $LASTEXITCODE -eq 0
if ($works) {
    docker compose run --rm --no-deps -T reedwing reedwing check
    $works = $LASTEXITCODE -eq 0
}
Remove-Item Env:YTDLP_VERSION

if (-not $works) {
    docker tag reedwing:previous reedwing:local
    Write-Host "yt-dlp $Version doesn't work, so nothing was changed."
    exit 1
}

$settings = @()
if (Test-Path .env) { $settings = @(Get-Content .env | Where-Object { $_ -notmatch '^YTDLP_VERSION=' }) }
$settings + "YTDLP_VERSION=$Version" | Set-Content .env
docker compose up -d
Write-Host "Reedwing now uses yt-dlp $Version."
