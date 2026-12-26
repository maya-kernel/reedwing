package ytmusic

import (
	"context"
	"strings"

	"github.com/maya-kernel/reedwing/internal/music"
	"github.com/maya-kernel/reedwing/internal/song"
)

const (
	podcastsPage = "FEmusic_non_music_audio"

	// Descriptions of episodes can be very long, and a list only shows their start.
	maxEpisodeText = 400

	// The first page has 20 episodes and the others 100. More pages are a longer wait for
	// everyone, and most people look for the newest.
	maxEpisodePages = 3
)

// Podcast reads a show with its newest episodes.
func (client *Client) Podcast(ctx context.Context, id, country string) (music.PodcastPage, error) {
	answer, err := client.browse(ctx, place{country: country}, id, "")
	if err != nil {
		return music.PodcastPage{}, err
	}
	header := readHeader(answer)
	if header.title == "" {
		return music.PodcastPage{}, ErrNotFound
	}

	header.browseID = id
	show, _ := header.asPodcast()
	page := music.PodcastPage{Podcast: show, Description: header.description, Episodes: []music.Episode{}}
	list := answer.first("musicShelfRenderer")
	page.Episodes = append(page.Episodes, episodesOf(show, list)...)
	for range maxEpisodePages - 1 {
		next := list.at("continuations", 0, "nextContinuationData", "continuation").string()
		if next == "" {
			break
		}
		more, err := client.ask(ctx, "browse", place{country: country}, map[string]any{"continuation": next})
		if err != nil {
			// The newest episodes are there, and those are worth showing.
			break
		}
		list = more.at("continuationContents", "musicShelfContinuation")
		page.Episodes = append(page.Episodes, episodesOf(show, list)...)
	}
	return page, nil
}

func episodesOf(show music.Podcast, list node) []music.Episode {
	episodes := []music.Episode{}
	for _, entry := range list.all("musicMultiRowListItemRenderer") {
		if episode, isEpisode := readEpisode(entry); isEpisode {
			episode.Podcast, episode.PodcastID = show.Title, show.ID
			episodes = append(episodes, episode)
		}
	}
	return episodes
}

// PopularPodcasts reads the shows YouTube Music puts first in a country.
func (client *Client) PopularPodcasts(ctx context.Context, country string) ([]music.Podcast, error) {
	answer, err := client.browse(ctx, place{country: country}, podcastsPage, "")
	if err != nil {
		return nil, err
	}

	shows := []music.Podcast{}
	seen := map[string]bool{}
	for _, card := range answer.all("musicTwoRowItemRenderer") {
		show, isShow := readCard(card).asPodcast()
		if isShow && !seen[show.ID] {
			seen[show.ID] = true
			shows = append(shows, show)
		}
	}
	return shows, nil
}

func readEpisode(entry node) (music.Episode, bool) {
	var small details
	small.read(entry.at("subtitle"))
	small.read(entry.first("durationText"))

	id := song.IDFromVideo(entry.at("onTap", "watchEndpoint", "videoId").string())
	_, isVideo := song.VideoFromID(id)
	title := entry.at("title").text()
	return music.Episode{
		ID:          id,
		Title:       title,
		Description: shorten(entry.at("description").text()),
		PublishedOn: small.publishedOn,
		DurationMs:  small.lengthMs,
		ArtworkURL:  pictureFrom(entry.at("thumbnail")),
	}, isVideo && title != ""
}

func shorten(text string) string {
	letters := []rune(text)
	if len(letters) <= maxEpisodeText {
		return text
	}
	return strings.TrimSpace(string(letters[:maxEpisodeText])) + "…"
}
