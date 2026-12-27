package ytmusic

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maya-kernel/reedwing/internal/music"
)

// savedAnswers says which saved answer belongs to a question. Its key is a part of the
// question that no other has.
var savedAnswers = map[string]string{
	kindFilters[Songs]:                       "search_songs",
	`"input"`:                                "suggest",
	`"browseId":"UCo36OSM_dp0KynQ02zibnsQ"`:  "artist",
	`"browseId":"MPADUCo36OSM_dp0KynQ02`:     "releases",
	`"browseId":"MPREb_X7QffEAYTTO"`:         "album",
	`"browseId":"VLOLAK5uy_nBZwH-`:           "album_playlist",
	`"browseId":"VLPLFgquLnL59alCl_2TQvOiD5`: "playlist",
	`"continuation":"4qmFsgJmEiZN`:           "podcast_more",
	`"continuation":"4qmFsgKH`:               "playlist_more",
	`"playlistId"`:                           "queue",
	`"browseId":"MPLY`:                       "lyrics",
	chartsPage + `"`:                         "charts",
	newReleasesPage:                          "new_releases",
	moodsPage + `"`:                          "moods",
	moodPage:                                 "decades",
	`"browseId":"MPSP`:                       "podcast",
	podcastsPage:                             "popular_podcasts",
}

func answerTo(question string) string {
	for part, name := range savedAnswers {
		if strings.Contains(question, part) {
			return name
		}
	}
	return "search_mixed"
}

func readSaved(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// openSaved is a client that gets saved answers instead of YouTube's.
func openSaved(t *testing.T, change func(name string, answer []byte) []byte) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		question, _ := io.ReadAll(request.Body)
		name := answerTo(string(question))
		_, _ = writer.Write(change(name, readSaved(t, name)))
	}))
	t.Cleanup(server.Close)
	return At(server.URL)
}

func asSaved(_ string, answer []byte) []byte { return answer }

func TestSearchPutsTheBestFirst(t *testing.T) {
	found, err := openSaved(t, asSaved).Search(t.Context(), "Anuv Jain", Everything, "IN")
	if err != nil {
		t.Fatal(err)
	}
	if found.Top != Artists || found.Artists[0].Name != "Anuv Jain" {
		t.Errorf("the top result is %q, %+v", found.Top, found.Artists)
	}
	song := found.Songs[0]
	if !strings.HasPrefix(song.ID, "yt-") || song.Album == "" || song.DurationMs == 0 || len(song.Artists) == 0 {
		t.Errorf("a song lacks something: %+v", song)
	}
	if len(found.Videos) == 0 || !found.Videos[0].IsVideo {
		t.Errorf("videos: %+v", found.Videos)
	}
	if len(found.Albums) == 0 || found.Albums[0].Kind != music.Single || found.Albums[0].Year == 0 {
		t.Errorf("albums: %+v", found.Albums)
	}
	if len(found.Playlists) == 0 || found.Playlists[0].Owner == "" {
		t.Errorf("playlists: %+v", found.Playlists)
	}
	for _, artist := range found.Artists {
		if artist.Name == "Example Listener" {
			t.Error("somebody's profile counts as an artist")
		}
	}
}

func TestSuggestions(t *testing.T) {
	suggestions, err := openSaved(t, asSaved).Suggest(t.Context(), "arij", "")
	if err != nil || len(suggestions) == 0 || suggestions[0] != "arijit singh" {
		t.Errorf("got %q, %v", suggestions, err)
	}
}

func TestArtistPage(t *testing.T) {
	page, err := openSaved(t, asSaved).Artist(t.Context(), "UCo36OSM_dp0KynQ02zibnsQ", "IN")
	if err != nil {
		t.Fatal(err)
	}
	if page.Name != "Anuv Jain" || page.ArtworkURL == "" || !strings.HasPrefix(page.Description, "Anuv Jain is") {
		t.Errorf("the top of the page: %+v", page.Artist)
	}
	if len(page.Songs) == 0 || len(page.Albums) == 0 || len(page.Videos) == 0 || len(page.SimilarArtists) == 0 {
		t.Errorf("a list is empty: %+v", page)
	}
	if len(page.Singles) != 3 || !slices.Equal(page.Singles[0].Artists, []string{"Anuv Jain"}) {
		t.Errorf("the full list of singles wasn't used: %+v", page.Singles)
	}
}

func TestAlbumPlaysSongsInsteadOfVideos(t *testing.T) {
	page, err := openSaved(t, asSaved).Album(t.Context(), "MPREb_X7QffEAYTTO", "US")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "Blurryface" || page.Year != 2015 || page.Kind != music.FullAlbum || page.Description == "" {
		t.Errorf("the top of the page: %+v", page.Album)
	}
	if len(page.Songs) != 4 {
		t.Fatalf("%d songs", len(page.Songs))
	}
	for _, song := range page.Songs {
		if song.IsVideo || song.Album != "Blurryface" || song.DurationMs == 0 || song.ArtworkURL == "" {
			t.Errorf("a song lacks something: %+v", song)
		}
	}
}

func TestLongPlaylistIsReadToTheEnd(t *testing.T) {
	client := openSaved(t, asSaved)
	const id = "PLFgquLnL59alCl_2TQvOiD5Vgm1hCaGSI"

	page, err := client.Playlist(t.Context(), id, "", 1000)
	if err != nil || page.Title != "Popular Music Videos" || page.Owner != "Music" || page.SongCount != 182 {
		t.Fatalf("got %+v, %v", page.Playlist, err)
	}
	if len(page.Songs) != 8 || page.IsPartial {
		t.Errorf("%d songs, partial: %t", len(page.Songs), page.IsPartial)
	}

	start, err := client.Playlist(t.Context(), id, "", 1)
	if err != nil || len(start.Songs) != 4 || !start.IsPartial {
		t.Errorf("%d songs, partial: %t, %v", len(start.Songs), start.IsPartial, err)
	}
}

func TestPlaylistKeepsSongsThatCountAsEpisodes(t *testing.T) {
	client := openSaved(t, func(_ string, answer []byte) []byte {
		return bytes.ReplaceAll(answer, []byte("MUSIC_VIDEO_TYPE_OMV"), []byte(episodeVideoType))
	})

	page, err := client.Playlist(t.Context(), "PLFgquLnL59alCl_2TQvOiD5Vgm1hCaGSI", "", 1000)
	if err != nil || len(page.Songs) != 8 {
		t.Errorf("%d songs, %v", len(page.Songs), err)
	}
}

func TestRadioLeavesOutTheSongItself(t *testing.T) {
	songs, err := openSaved(t, asSaved).SongRadio(t.Context(), "-BJt4fCAtZE", "IN")
	if err != nil || len(songs) != 3 {
		t.Fatalf("%d songs, %v", len(songs), err)
	}
	if songs[0].Title != "Husn" || songs[0].Album != "Husn" || songs[0].DurationMs != 218_000 {
		t.Errorf("got %+v", songs[0])
	}
}

func TestASongIsFoundByItsVideo(t *testing.T) {
	client := openSaved(t, asSaved)
	found, err := client.Song(t.Context(), "-BJt4fCAtZE")
	if err != nil || found.ID != "yt--BJt4fCAtZE" || found.Title == "" || found.DurationMs == 0 {
		t.Errorf("got %+v, %v", found, err)
	}
	// The queue starts with another song than the one asked for.
	if _, err := client.Song(t.Context(), "abcdefghijk"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestLyrics(t *testing.T) {
	text, source, err := openSaved(t, asSaved).Lyrics(t.Context(), "-BJt4fCAtZE")
	if err != nil || text != "First line\nSecond line" || source != "LyricFind" {
		t.Errorf("got %q from %q, %v", text, source, err)
	}
}

func TestChartsKnowTheirCountry(t *testing.T) {
	client := openSaved(t, asSaved)
	charts, err := client.Charts(t.Context(), "IN")
	if err != nil || charts.Country != "IN" || len(charts.Countries) < 5 {
		t.Fatalf("got %+v, %v", charts, err)
	}
	if !strings.HasPrefix(charts.SongLists[0].Title, "Trending") || len(charts.Artists) != 4 {
		t.Errorf("got %+v", charts)
	}
	var genres []string
	for _, list := range charts.GenreLists {
		genres = append(genres, list.Title)
	}
	if want := []string{"Tamil", "Telugu", "Bhojpuri", "Hindi"}; !slices.Equal(genres, want) {
		t.Errorf("got the genres %q", genres)
	}
	if charts, _ := client.Charts(t.Context(), "NP"); charts.Country != "" {
		t.Errorf("a country without charts got those of %q", charts.Country)
	}
}

func TestChartsAreNamedAfterTheirGenre(t *testing.T) {
	for title, want := range map[string]string{
		"Top Weekly Videos Tamil":                               "Tamil",
		"Top 50 Country & Americana Music Videos United States": "Country & Americana",
		"Top 50 Hard Rock & Metal Music Videos United States":   "Hard Rock & Metal",
		"Something they thought of later":                       "Something they thought of later",
	} {
		if named := namedAfterGenres([]music.Playlist{{Title: title}}); named[0].Title != want {
			t.Errorf("%q became %q", title, named[0].Title)
		}
	}
}

func TestNewReleases(t *testing.T) {
	releases, err := openSaved(t, asSaved).NewReleases(t.Context(), "IN")
	albums := releases.Albums
	if err != nil || len(albums) == 0 || albums[0].ArtworkURL == "" || len(albums[0].Artists) == 0 {
		t.Errorf("got %+v, %v", albums, err)
	}
	// Not the mix before it, which is made for whoever asks.
	if !IsEditorsPlaylistID(releases.SongListID) {
		t.Errorf("the new songs are in %q", releases.SongListID)
	}
}

func TestMoodsAreSorted(t *testing.T) {
	client := openSaved(t, asSaved)
	moods, err := client.Moods(t.Context(), "IN", "")
	if err != nil {
		t.Fatal(err)
	}
	if moods.Moods[0].Title != "Chill" || moods.Moods[0].Color != "#a4c5ff" || moods.Genres[0].Title != "Arabic" {
		t.Errorf("got %+v", moods)
	}
	if len(moods.Decades) == 0 || moods.Decades[0].Title != "2010s" {
		t.Fatalf("decades: %+v", moods.Decades)
	}

	decade, err := client.Mood(t.Context(), moods.Decades[1].ID, "IN", "")
	if err != nil || decade.Title != "2000s" || len(decade.Rows) != 1 || len(decade.Rows[0].Playlists) == 0 {
		t.Errorf("got %+v, %v", decade, err)
	}
}

func TestPodcasts(t *testing.T) {
	client := openSaved(t, asSaved)
	page, err := client.Podcast(t.Context(), "MPSPPLnvz9UqBVRg_UGiBXBHBGsXge-HYeqxya", "IN")
	if err != nil || page.Title != "Example Show" || page.Author != "Example Host" || len(page.Episodes) == 0 {
		t.Fatalf("got %+v, %v", page, err)
	}
	episode := page.Episodes[0]
	if episode.DurationMs != 19*60*1000 || episode.PublishedOn == "" || episode.Podcast != page.Title {
		t.Errorf("got %+v", episode)
	}
	if last := page.Episodes[len(page.Episodes)-1]; last.Title != "An older episode" || last.Podcast != page.Title {
		t.Errorf("the show ends with %+v", last)
	}

	shows, err := client.PopularPodcasts(t.Context(), "IN")
	if err != nil || len(shows) == 0 || shows[0].Author == "" {
		t.Errorf("got %+v, %v", shows, err)
	}
}

// readEverything asks every question there is.
func readEverything(t *testing.T, client *Client) {
	ctx := t.Context()
	_, _ = client.Search(ctx, "words", Everything, "")
	_, _ = client.Suggest(ctx, "words", "")
	_, _ = client.Artist(ctx, "UCo36OSM_dp0KynQ02zibnsQ", "")
	_, _ = client.Album(ctx, "MPREb_X7QffEAYTTO", "")
	_, _ = client.Playlist(ctx, "PLFgquLnL59alCl_2TQvOiD5Vgm1hCaGSI", "", 1000)
	_, _ = client.SongRadio(ctx, "-BJt4fCAtZE", "")
	_, _ = client.ArtistRadio(ctx, "UCo36OSM_dp0KynQ02zibnsQ", "")
	_, _ = client.AlbumRadio(ctx, "MPREb_X7QffEAYTTO", "")
	_, _, _ = client.Lyrics(ctx, "-BJt4fCAtZE")
	_, _ = client.Charts(ctx, "IN")
	_, _ = client.NewReleases(ctx, "")
	_, _ = client.Moods(ctx, "", "hi")
	_, _ = client.Mood(ctx, "ggMPOg1uX253QXk4VXN5NGdj.2000s", "", "")
	_, _ = client.Podcast(ctx, "MPSPPLnvz9UqBVRg_UGiBXBHBGsXge-HYeqxya", "")
	_, _ = client.PopularPodcasts(ctx, "")
}

func TestAChangedAnswerIsNothingInsteadOfACrash(t *testing.T) {
	for _, answer := range []string{`{}`, `{"contents":[]}`, `{"contents":"text"}`, `{"header":7,"contents":{"a":[null,1]}}`} {
		readEverything(t, openSaved(t, func(string, []byte) []byte { return []byte(answer) }))
	}

	names := map[string]bool{}
	for _, name := range append(slices.Collect(mapValues(savedAnswers)), "search_mixed") {
		var answer any
		if err := json.Unmarshal(readSaved(t, name), &answer); err != nil {
			t.Fatal(err)
		}
		collectNames(answer, names)
	}
	for name := range names {
		readEverything(t, openSaved(t, func(_ string, answer []byte) []byte {
			return []byte(strings.ReplaceAll(string(answer), `"`+name+`":`, `"changed":`))
		}))
	}
}

func collectNames(value any, names map[string]bool) {
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			collectNames(item, names)
		}
	case map[string]any:
		for name, item := range value {
			names[name] = true
			collectNames(item, names)
		}
	}
}

func mapValues(values map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for _, value := range values {
			if !yield(value) {
				return
			}
		}
	}
}

func TestARefusalStopsTheQuestions(t *testing.T) {
	asked := 0
	status := http.StatusTooManyRequests
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		asked++
		writer.WriteHeader(status)
		io.WriteString(writer, "{}")
	}))
	defer server.Close()

	client := At(server.URL)
	for range 3 {
		if _, err := client.Suggest(t.Context(), "words", ""); !errors.Is(err, ErrRefused) {
			t.Errorf("got %v", err)
		}
	}
	if asked != 1 {
		t.Errorf("YouTube was asked %d times", asked)
	}

	status = http.StatusOK
	client.refusals.restsUntil = time.Now()
	for range 2 {
		if _, err := client.Suggest(t.Context(), "words", ""); err != nil {
			t.Errorf("got %v after the rest", err)
		}
	}
	if asked != 3 {
		t.Errorf("YouTube was asked %d times", asked)
	}
}
