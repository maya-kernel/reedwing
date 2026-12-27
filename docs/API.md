# Addon API, version 1

Any player can use these calls, and any addon can offer them. Finding and playing a song is
all an addon must do. Everything else is optional: the manifest says what there is.

- [The key](#the-key) and [links](#a-link-instead-of-an-address-and-a-key)
- [What the addon is](#get-manifest)
- Playing: [match](#post-v1match), [prepare](#post-v1prepareid), [stream](#get-v1streamid),
  [download](#get-v1downloadid), [skips](#get-v1skipsid)
- Finding: [search](#get-v1search), [suggest](#get-v1suggest),
  [artists](#get-v1artistsid), [albums](#get-v1albumsid), [playlists](#get-v1playlistsid),
  [podcasts](#get-v1podcasts), [stations](#get-v1stations)
- Browsing: [home](#get-v1home), [moods](#get-v1moods), [radio](#post-v1radio)
- For the library: [import](#post-v1import), [lyrics](#post-v1lyrics)
- [Songs, albums and the rest](#songs-albums-and-the-rest), [errors](#errors)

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

Says what the addon is. No key needed. Asked with one, it lists only what that key may use,
so a player that has a key should send it.

```json
{
  "id": "reedwing",
  "name": "Reedwing",
  "version": "0.4.0",
  "contract": 1,
  "capabilities": ["match", "prepare", "stream", "search", "pages", "radio", "home"],
  "logo": "/assets/logo.svg?v=0.4.0"
}
```

`contract` is the version of this document. A player should refuse a number it doesn't
know.

`capabilities` names what the addon can do. The first three below are always there. A player
ignores names it doesn't know, and never makes the calls of one that isn't listed.

| Capability | Calls |
| --- | --- |
| `match`, `prepare`, `stream` | The calls with these names |
| `download` | `/v1/download/{id}` |
| `skips` | `/v1/skips/{id}` |
| `search` | `/v1/search`, `/v1/suggest` |
| `pages` | `/v1/artists/{id}`, `/v1/albums/{id}`, `/v1/playlists/{id}` |
| `podcasts` | `/v1/podcasts`, `/v1/podcasts/{id}`, and podcasts in a search |
| `stations` | `/v1/stations` |
| `home` | `/v1/home` |
| `moods` | `/v1/moods`, `/v1/moods/{id}` |
| `radio` | `/v1/radio` |
| `import` | `/v1/import` |
| `lyrics` | `/v1/lyrics` |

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
      "durationMs": 214000
    }
  ]
}
```

They are guesses. The player compares title, artist and length, and refuses live
versions, covers and remixes nobody asked for. An empty list means nothing was found.

## `POST /v1/prepare/{id}`

Gets a song ready, usually the next one in the queue. Answers `202` at once.

## `GET /v1/stream/{id}`

Sends the audio of a song, a video or an episode, as `audio/mp4`, `audio/webm` or, for keys the
host allows lossless, `audio/flac`. An MP4 is whole, not fragmented, wherever the source offers
one, because some players can't play fragments. `Range` requests work at any point, also while the song is still loading. The
`ETag` changes when the same song comes from another file, so send it back as `If-Range` to
avoid joining two files.

A live station arrives as `audio/mpeg` or `audio/aac`, without an end and without
`Content-Length`. `Range` is ignored.

## `GET /v1/download/{id}`

Sends the song like `/v1/stream/{id}`, for keeping. It is an ordinary M4A file whenever
there is one, which has room for a cover and lyrics. It may take some seconds to start.

## `GET /v1/skips/{id}`

Says which parts of a video aren't music, such as talking before a song, so the player can
jump over them. They are in order and don't overlap. Most songs have none. Ask when the song
starts: a video that plays as a lossless song has none either.

```json
{ "skips": [{ "startMs": 0, "endMs": 21808 }] }
```

## `GET /v1/search`

| Parameter | Meaning |
| --- | --- |
| `q` | What to look for, up to 300 characters |
| `kind` | `songs`, `videos`, `albums`, `artists`, `playlists` or `podcasts`. Without it, some of each |
| `country` | Two letters, such as `IN`. Optional: whose listeners to answer for |

```json
{
  "top": "artists",
  "songs": [], "videos": [], "albums": [], "artists": [], "playlists": [], "podcasts": []
}
```

Every list holds the best first. `top` names the list whose first entry is the best match of
all, and is left out when nothing stands out. Videos are apart from songs, so a player can
show them below.

## `GET /v1/suggest`

Completes what someone has typed so far. Takes `q` and `country`.

```json
{ "suggestions": ["example artist", "example artist songs"] }
```

## `GET /v1/artists/{id}`

An artist with a `description`, `songs`, `albums`, `singles`, `videos`, `playlists` and
`similarArtists`. Pages take `country` too.

## `GET /v1/albums/{id}`

An album with a `description` and its `songs`, in order.

## `GET /v1/playlists/{id}`

A playlist with a `description` and its `songs`, in order. `isPartial` is true when it goes on
after the last one.

## `GET /v1/podcasts`

Popular shows, as `{"podcasts": []}`. Takes `country`.

## `GET /v1/podcasts/{id}`

A show with a `description` and its `episodes`, the newest first: up to about 200. An
episode's `id` works wherever a song's does.

## `GET /v1/stations`

Live radio, as `{"stations": []}`, popular broadcasters first. Takes `q` for a name, or `country`
for up to 400 of that country's stations. `languages` and `tags` say what a station plays, in
the directory's own words.

## `GET /v1/home`

Rows for a start page. Takes `country`.

```json
{
  "rows": [
    { "id": "top-songs", "category": "top-songs", "title": "Top songs", "country": "IN", "songs": [] },
    { "id": "language-hi", "category": "language", "language": "hi", "title": "Hindi music", "playlists": [] },
    { "id": "mix", "title": "Something of the addon's own", "songs": [] }
  ]
}
```

Each row holds one list: `songs`, `albums`, `artists`, `playlists` or `countries`. `country`
says whose list it is, and is left out when it is the whole world's. That can happen when a
country has no list of its own.

`category` tells the player what a row is, so it can use its own title and show each kind
only once when several addons have it. A row without one is shown with its `title`.

| Category | Holds |
| --- | --- |
| `top-songs` | What people listen to most now |
| `new-songs` | Songs that just came out |
| `new-releases` | New albums and singles |
| `biggest-hits` | Playlists of hits |
| `popular-artists` | Artists people listen to most now |
| `popular-albums` | Albums people listen to most now |
| `genre-charts` | Playlists of what people listen to most in one genre or language each, named after it |
| `countries` | Codes of countries that have lists of their own, to ask for with `country` |
| `language` | Music in the `language` given |

## `GET /v1/moods`

Tiles that lead to playlists. Takes `country`, and `language` for the titles, such as `hi`.

```json
{
  "moods": [{ "id": "ggMPOg1u", "title": "Chill", "color": "#a4c5ff" }],
  "genres": [],
  "decades": []
}
```

An `id` is the same in every language.

## `GET /v1/moods/{id}`

What is behind a tile. Takes the same.

```json
{ "title": "Chill", "rows": [{ "title": "Featured playlists", "playlists": [] }] }
```

## `POST /v1/radio`

Songs that go with something, about 25 to 50. Send one of `songId`, `artistId`, `albumId` and
`playlistId`, or a song's details as for `/v1/match`. With both, the details are used when the
id is from somewhere else.

```json
{ "songId": "yt-abcdefghijk", "title": "Example Song", "artists": ["Example Artist"] }
```

The answer is `{"songs": []}`, without the song itself.

## `POST /v1/import`

Reads a playlist or an album from its address, for keeping in the player's library. The answer
is the same as for `/v1/playlists/{id}`, with up to 5,000 songs, and can take a minute.

```json
{ "url": "https://music.youtube.com/playlist?list=PLabcdefghijkl" }
```

## `POST /v1/lyrics`

Takes the same as `/v1/match`, and `songId` if it is known.

```json
{ "text": "First line\nSecond line", "source": "Example Lyrics" }
```

`source` must be shown below the text. `404` means there are none.

## `GET /health`

Answers `{"ok": true}` while the addon is running. No key needed.

## Songs, albums and the rest

Fields that aren't known are left out, except `id` and the title or name.

```json
{
  "id": "yt-abcdefghijk",
  "title": "Example Song",
  "artists": ["Example Artist"],
  "artistId": "UCabcdefghijklmnopqrstuv",
  "album": "Example Album",
  "albumId": "MPREb_abcdefghijk",
  "durationMs": 214000,
  "artworkUrl": "https://example.com/cover.jpg",
  "isExplicit": true,
  "isVideo": true
}
```

| Kind | Fields besides `id` and `artworkUrl` |
| --- | --- |
| Album | `title`, `artists`, `artistId`, `kind` (`album`, `single` or `ep`), `year`, `isExplicit` |
| Artist | `name` |
| Playlist | `title`, `owner`, `songCount` |
| Podcast | `title`, `author` |
| Episode | `title`, `podcast`, `podcastId`, `description`, `publishedOn` (a day), `durationMs` |
| Station | `name`, `country`, `languages`, `tags` |

`artistId` is the first artist's. An id only means something to the addon it came from.
`artworkUrl` opens without a key. It is the largest picture there is: usually a square cover,
also for a video when its song has one. Other videos have a wide still, 1280 x 720 where
that exists.

## Errors

```json
{ "code": "not_found", "message": "There is no song with this id." }
```

| Status | Code | Meaning |
| --- | --- | --- |
| 400 | `invalid_body`, `invalid_song`, `invalid_search`, `invalid_kind` | The request can't be understood |
| 400 | `unsupported_link` | This address can't be imported |
| 401 | `unauthorized` | The key is missing, wrong or switched off |
| 403 | `switched_off` | This key can't use this. Ask for the manifest again |
| 404 | `not_found` | Nothing has this id, or it is private |
| 502 | `search_failed`, `playback_failed` | A source isn't working; try again later |
| 503 | `busy` | Too many songs are loading, too many people are listening or a source refuses for a while; wait for `Retry-After` seconds |
