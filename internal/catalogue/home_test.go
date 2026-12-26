package catalogue

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/maya-kernel/reedwing/internal/covers"
	"github.com/maya-kernel/reedwing/internal/listed"
	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
	"github.com/maya-kernel/reedwing/internal/ytmusic"
)

// savedMusic answers like YouTube Music, but only what Home asks. Its new releases don't
// work when they are broken.
func savedMusic(t *testing.T, areReleasesBroken bool) *Catalogue {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		question, _ := io.ReadAll(request.Body)
		name := "playlist"
		switch {
		case strings.Contains(string(question), "FEmusic_charts"):
			name = "charts"
		case strings.Contains(string(question), "FEmusic_new_releases") && areReleasesBroken:
			http.Error(writer, "", http.StatusInternalServerError)
			return
		case strings.Contains(string(question), "FEmusic_new_releases"):
			name = "new_releases"
		case strings.Contains(string(question), "hindi hits"):
			name = "search_mixed"
		}
		http.ServeFile(writer, request, filepath.Join("..", "ytmusic", "testdata", name+".json"))
	}))
	t.Cleanup(server.Close)
	source := ytmusic.At(server.URL)
	covers, err := covers.Open(source, filepath.Join(t.TempDir(), "covers.json"))
	if err != nil {
		t.Fatal(err)
	}
	songs, err := listed.Open(source, filepath.Join(t.TempDir(), "songs.json"))
	if err != nil {
		t.Fatal(err)
	}
	return New(source, covers, songs)
}

func rowIDs(rows []music.Row) []string {
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func everything(music.Category) bool { return true }

func TestHomeHoldsWhatIsWanted(t *testing.T) {
	catalogue := savedMusic(t, false)
	rows, err := catalogue.Home(t.Context(), HomeWishes{Country: "IN", Languages: []string{"hi"}, IsWanted: everything})
	want := []string{"top-songs", "popular-artists", "countries", "new-releases", "language-hi"}
	if err != nil || !slices.Equal(rowIDs(rows), want) {
		t.Fatalf("got %v, %v", rowIDs(rows), err)
	}
	if len(rows[0].Songs) == 0 || rows[0].Country != "IN" || len(rows[1].Artists) == 0 || len(rows[2].Countries) == 0 {
		t.Errorf("a row is empty: %+v", rows)
	}

	rows, err = catalogue.Home(t.Context(), HomeWishes{Country: "IN", IsWanted: func(category music.Category) bool {
		return category == music.PopularArtists
	}})
	if err != nil || !slices.Equal(rowIDs(rows), []string{"popular-artists"}) {
		t.Errorf("got %v, %v", rowIDs(rows), err)
	}
}

func TestOneBrokenRowDoesNotEmptyHome(t *testing.T) {
	catalogue := savedMusic(t, true)
	rows, err := catalogue.Home(t.Context(), HomeWishes{Country: "IN", IsWanted: everything})
	if err != nil || !slices.Equal(rowIDs(rows), []string{"top-songs", "popular-artists", "countries"}) {
		t.Errorf("got %v, %v", rowIDs(rows), err)
	}
}

func TestListedSongsAreRemembered(t *testing.T) {
	catalogue := savedMusic(t, false)
	page, err := catalogue.Playlist(t.Context(), "PLexample", "IN")
	if err != nil || len(page.Songs) == 0 {
		t.Fatalf("got %d songs, %v", len(page.Songs), err)
	}
	for _, shown := range page.Songs {
		videoID, _ := song.VideoFromID(shown.ID)
		known, err := catalogue.listed.Song(t.Context(), videoID)
		if err != nil || known.Title != shown.Title || !slices.Equal(known.Artists, shown.Artists) {
			t.Errorf("%s: got %q, %v", shown.Title, known.Title, err)
		}
	}
}
