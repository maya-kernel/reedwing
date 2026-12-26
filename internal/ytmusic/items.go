package ytmusic

import (
	"strings"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	songVideoType    = "MUSIC_VIDEO_TYPE_ATV"
	episodeVideoType = "MUSIC_VIDEO_TYPE_PODCAST_EPISODE"
	explicitMark     = "MUSIC_EXPLICIT_BADGE"
)

// item is anything a list can hold: what it is called, where it leads and what the
// small texts beside it say.
type item struct {
	title      string
	videoID    string
	videoType  string
	browseID   string
	picture    string
	isExplicit bool
	details
}

// itemsFrom reads the entries of a list, whichever way it shows them.
func itemsFrom(entries []node) []item {
	items := make([]item, 0, len(entries))
	for _, entry := range entries {
		if row := entry.at("musicResponsiveListItemRenderer"); row.exists() {
			items = append(items, readRow(row))
		}
		if card := entry.at("musicTwoRowItemRenderer"); card.exists() {
			items = append(items, readCard(card))
		}
		if queued := queuedIn(entry); queued.exists() {
			items = append(items, readQueued(queued))
		}
	}
	return items
}

// queuedIn finds an entry of a queue. One that also has a video comes wrapped with it.
func queuedIn(entry node) node {
	const queued = "playlistPanelVideoRenderer"
	if wrapped := entry.at("playlistPanelVideoWrapperRenderer", "primaryRenderer", queued); wrapped.exists() {
		return wrapped
	}
	return entry.at(queued)
}

// readRow reads a line of a list: a title, and columns beside it.
func readRow(row node) item {
	columns := row.at("flexColumns").items()
	if len(columns) == 0 {
		return item{}
	}
	const column = "musicResponsiveListItemFlexColumnRenderer"
	title := columns[0].at(column, "text")
	watch := title.at("runs", 0, "navigationEndpoint", "watchEndpoint")
	if !watch.exists() {
		watch = row.at("overlay").first("watchEndpoint")
	}

	read := item{
		title:      title.text(),
		videoID:    orDefault(row.at("playlistItemData", "videoId").string(), watch.at("videoId").string()),
		videoType:  videoTypeFrom(watch),
		browseID:   row.at("navigationEndpoint", "browseEndpoint", "browseId").string(),
		picture:    pictureFrom(row.at("thumbnail")),
		isExplicit: isExplicit(row.at("badges")),
	}
	for _, other := range columns[1:] {
		read.read(other.at(column, "text"))
	}
	for _, fixed := range row.at("fixedColumns").items() {
		read.read(fixed.at("musicResponsiveListItemFixedColumnRenderer", "text"))
	}
	return read
}

// readCard reads a picture with two lines below it.
func readCard(card node) item {
	watch := card.at("navigationEndpoint", "watchEndpoint")
	read := item{
		title:      card.at("title").text(),
		videoID:    watch.at("videoId").string(),
		videoType:  videoTypeFrom(watch),
		browseID:   card.at("navigationEndpoint", "browseEndpoint", "browseId").string(),
		picture:    pictureFrom(card.at("thumbnailRenderer")),
		isExplicit: isExplicit(card.at("subtitleBadges")),
	}
	read.read(card.at("subtitle"))
	return read
}

// readQueued reads an entry of the queue that radio gives.
func readQueued(entry node) item {
	read := item{
		title:      entry.at("title").text(),
		videoID:    entry.at("videoId").string(),
		videoType:  videoTypeFrom(entry.at("navigationEndpoint", "watchEndpoint")),
		picture:    pictureFrom(entry.at("thumbnail")),
		isExplicit: isExplicit(entry.at("badges")),
	}
	read.read(entry.at("longBylineText"))
	read.read(entry.at("lengthText"))
	return read
}

func videoTypeFrom(watch node) string {
	return watch.at("watchEndpointMusicSupportedConfigs", "watchEndpointMusicConfig", "musicVideoType").string()
}

func isExplicit(badges node) bool {
	for _, icon := range badges.all("iconType") {
		if icon.string() == explicitMark {
			return true
		}
	}
	return false
}

func (read item) asSong() (music.Song, bool) {
	if read.videoType == episodeVideoType || read.kind == "Episode" {
		return music.Song{}, false
	}
	return read.asPlaylistEntry()
}

// asPlaylistEntry keeps episodes too. A song counts as one when its uploader has a podcast.
func (read item) asPlaylistEntry() (music.Song, bool) {
	id := song.IDFromVideo(read.videoID)
	_, isVideo := song.VideoFromID(id)
	if !isVideo || read.title == "" {
		return music.Song{}, false
	}
	return music.Song{
		ID:         id,
		Title:      read.title,
		Artists:    read.artists,
		ArtistID:   read.artistID,
		Album:      read.album,
		AlbumID:    read.albumID,
		DurationMs: read.lengthMs,
		ArtworkURL: read.picture,
		IsExplicit: read.isExplicit,
		IsVideo:    read.videoType != "" && read.videoType != songVideoType,
	}, true
}

func (read item) asAlbum() (music.Album, bool) {
	if !IsAlbumID(read.browseID) || read.title == "" {
		return music.Album{}, false
	}
	return music.Album{
		ID:         read.browseID,
		Title:      read.title,
		Artists:    read.artists,
		ArtistID:   read.artistID,
		Kind:       releaseKinds[read.kind],
		Year:       read.year,
		ArtworkURL: read.picture,
		IsExplicit: read.isExplicit,
	}, true
}

func (read item) asArtist() (music.Artist, bool) {
	isPerson := read.kind == "Profile"
	if !IsArtistID(read.browseID) || read.title == "" || isPerson {
		return music.Artist{}, false
	}
	return music.Artist{ID: read.browseID, Name: read.title, ArtworkURL: read.picture}, true
}

func (read item) asPlaylist() (music.Playlist, bool) {
	id, isPlaylist := playlistFromBrowse(read.browseID)
	if !isPlaylist || read.title == "" {
		return music.Playlist{}, false
	}
	return music.Playlist{
		ID:         id,
		Title:      read.title,
		Owner:      strings.Join(read.artists, ", "),
		SongCount:  read.songCount,
		ArtworkURL: read.picture,
	}, true
}

func (read item) asPodcast() (music.Podcast, bool) {
	if !IsPodcastID(read.browseID) || read.title == "" {
		return music.Podcast{}, false
	}
	return music.Podcast{
		ID:         read.browseID,
		Title:      read.title,
		Author:     strings.Join(read.artists, ", "),
		ArtworkURL: read.picture,
	}, true
}

// listOf keeps what the items are of one kind. The list is never nil: players get [].
func listOf[Kind any](items []item, read func(item) (Kind, bool)) []Kind {
	found := make([]Kind, 0, len(items))
	for _, entry := range items {
		if value, isKind := read(entry); isKind {
			found = append(found, value)
		}
	}
	return found
}

// songsFrom leaves out songs without an artist, unless there is one to fill in.
func songsFrom(items []item, fallback details, picture string) []music.Song {
	return readSongs(items, fallback, picture, item.asSong)
}

func playlistEntriesFrom(items []item, picture string) []music.Song {
	return readSongs(items, details{}, picture, item.asPlaylistEntry)
}

func readSongs(items []item, fallback details, picture string, asSong func(item) (music.Song, bool)) []music.Song {
	return listOf(items, func(read item) (music.Song, bool) {
		if len(read.artists) == 0 {
			read.artists, read.artistID = fallback.artists, fallback.artistID
		}
		if read.album == "" {
			read.album, read.albumID = fallback.album, fallback.albumID
		}
		if read.picture == "" {
			read.picture = picture
		}
		found, isSong := asSong(read)
		return found, isSong && len(found.Artists) > 0
	})
}
