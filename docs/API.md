# Addon API, version 1

Any player can use these calls, and any addon can offer them.

## The key

Every call except `/manifest` and `/health` needs the key, sent as:

```
Authorization: Bearer <key>
```

Media players that can't send headers may add `?access_token=<key>` to a stream
address instead.

## A link instead of an address and a key

An addon may give people one link that holds both:

```
https://music.example.com/<key>/manifest.json
```

A player that accepts links takes off `/manifest.json`. The last part of what is left is
the key, and everything before it is the address. It then makes the calls below as usual.

Asked with that key, the link answers with the same JSON as `/manifest`, or `401` when the
key is wrong or switched off. A browser, which asks for `text/html`, gets a page for
changing the link's choices. Links are optional: an addon can offer only an address and a
key.

## `GET /manifest`

Says what the addon is. No key needed.

```json
{
  "id": "reedwing",
  "name": "Reedwing",
  "version": "0.2.0",
  "contract": 1,
  "capabilities": ["match", "prepare", "stream"],
  "logo": "/assets/logo.svg?v=0.2.0"
}
```

`contract` is the version of this document. A player should refuse a number it doesn't
know.

`logo` is optional: a square picture for the player to show. It is a path that is added to
the address, or a full address, and opens without a key. A changed logo gets a new address.

## `POST /v1/match`

Finds a song.

```json
{
  "title": "Example Song",
  "artists": ["Example Artist"],
  "album": "Example Album",
  "durationMs": 213000,
  "musicBrainzId": "b1a9c0e9-d987-4042-ae91-78d6a3267d69",
  "isrc": "USRC17607839"
}
```

Only `title` is required. An addon may ignore the fields it has no use for; Reedwing
searches by title and artists.

The answer holds up to five candidates, the most likely first:

```json
{
  "candidates": [
    {
      "id": "yt-abcdefghijk",
      "title": "Example Song",
      "artist": "Example Artist",
      "durationMs": 214000,
      "source": "youtube"
    }
  ]
}
```

They are guesses. The player compares title, artist and length, and refuses live
versions, covers and remixes nobody asked for. An empty list means nothing was found.

## `POST /v1/prepare/{id}`

Gets a song ready, usually the next one in the queue. Answers `202` at once.

## `GET /v1/stream/{id}`

Sends the audio, as `audio/mp4` or `audio/webm`. An MP4 is whole, not fragmented, wherever
the source offers one, because some players can't play fragments. `Range` requests work at any point,
also while the song is still loading. The `ETag` changes when the same song comes from
another file, so send it back as `If-Range` to avoid joining two files.

## `GET /health`

Answers `{"ok": true}` while the addon is running. No key needed.

## Errors

```json
{ "code": "not_found", "message": "There is no song with this id." }
```

| Status | Code | Meaning |
| --- | --- | --- |
| 400 | `invalid_body`, `invalid_song` | The request can't be understood |
| 401 | `unauthorized` | The key is missing, wrong or switched off |
| 404 | `not_found` | No song has this id |
| 502 | `search_failed`, `playback_failed` | A source isn't working; try again later |
| 503 | `busy` | Too many songs are loading or too many people are listening; wait for `Retry-After` seconds |
