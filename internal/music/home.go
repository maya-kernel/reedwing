package music

import "slices"

// Category is what a Home row is about. Players know these and name them themselves.
type Category string

const (
	TopSongs       Category = "top-songs"
	NewSongs       Category = "new-songs"
	NewReleases    Category = "new-releases"
	BiggestHits    Category = "biggest-hits"
	PopularArtists Category = "popular-artists"
	GenreCharts    Category = "genre-charts"
	Countries      Category = "countries"
	LanguageMusic  Category = "language"
)

var categories = []Category{TopSongs, NewSongs, NewReleases, BiggestHits, PopularArtists, GenreCharts, Countries}

// IsCategory says whether people can switch this category off. Languages have a choice
// of their own.
func IsCategory(category Category) bool {
	return slices.Contains(categories, category)
}

// Row is one row of Home. Only one of the lists is filled.
type Row struct {
	ID       string   `json:"id"`
	Category Category `json:"category,omitempty"`
	Title    string   `json:"title"`
	// Country is whose music this is. It is empty when it is the whole world's.
	Country  string `json:"country,omitempty"`
	Language string `json:"language,omitempty"`

	Songs     []Song     `json:"songs,omitempty"`
	Albums    []Album    `json:"albums,omitempty"`
	Artists   []Artist   `json:"artists,omitempty"`
	Playlists []Playlist `json:"playlists,omitempty"`
	// Countries are codes of the countries that have lists of their own.
	Countries []string `json:"countries,omitempty"`
}
