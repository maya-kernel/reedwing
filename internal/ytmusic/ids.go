package ytmusic

import (
	"regexp"
	"strings"
)

// Ids come back from players, so only what looks like one of YouTube's is asked for.
var (
	artistIDPattern   = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	albumIDPattern    = regexp.MustCompile(`^MPREb_[A-Za-z0-9_-]{8,20}$`)
	playlistIDPattern = regexp.MustCompile(`^(PL|OLAK5uy_|RDCLAK5uy_|RDTMAK5uy_|FL|UU|LL)[A-Za-z0-9_-]{8,60}$`)
	podcastIDPattern  = regexp.MustCompile(`^MPSP[A-Za-z0-9_-]{10,60}$`)
	moodIDPattern     = regexp.MustCompile(`^[A-Za-z0-9_%=-]{8,120}(\.[0-9]{4}s)?$`)
)

const (
	editorsPrefix        = "RDCLAK5uy_"
	albumPrefix          = "MPRE"
	artistPrefix         = "UC"
	playlistBrowsePrefix = "VL"
	podcastPrefix        = "MPSP"
)

// IsArtistID says whether id looks like an artist's.
func IsArtistID(id string) bool { return artistIDPattern.MatchString(id) }

// IsAlbumID says whether id looks like a release's.
func IsAlbumID(id string) bool { return albumIDPattern.MatchString(id) }

// IsPlaylistID says whether id looks like a playlist's.
func IsPlaylistID(id string) bool { return playlistIDPattern.MatchString(id) }

// IsEditorsPlaylistID says whether id looks like one of YouTube Music's own playlists.
func IsEditorsPlaylistID(id string) bool {
	return IsPlaylistID(id) && strings.HasPrefix(id, editorsPrefix)
}

// IsPodcastID says whether id looks like a show's.
func IsPodcastID(id string) bool { return podcastIDPattern.MatchString(id) }

// IsMoodID says whether id looks like a mood's or a genre's.
func IsMoodID(id string) bool { return moodIDPattern.MatchString(id) }

// playlistFromBrowse returns the playlist behind the address of its page.
func playlistFromBrowse(browseID string) (string, bool) {
	id, isPlaylist := strings.CutPrefix(browseID, playlistBrowsePrefix)
	return id, isPlaylist && IsPlaylistID(id)
}
