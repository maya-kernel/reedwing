package releases

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// GitHub is a file that a project on GitHub adds to each of its releases.
type GitHub struct {
	// API is https://api.github.com, except in tests.
	API string
	// Repository looks like owner/name.
	Repository string
	// File is what is needed of a release. {version} in it stands for the version.
	File string
	// Series is how the versions begin that Reedwing can work with, such as "4.".
	Series string
}

type gitHubRelease struct {
	Version   string    `json:"tag_name"`
	Published time.Time `json:"published_at"`
	IsDraft   bool      `json:"draft"`
	IsTrial   bool      `json:"prerelease"`
	Assets    []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

// Newest finds the last release in the series.
func (project GitHub) Newest(ctx context.Context) (Release, error) {
	var published []gitHubRelease
	address := project.API + "/repos/" + project.Repository + "/releases?per_page=30"
	headers := http.Header{"Accept": {"application/vnd.github+json"}}
	if _, err := askJSON(ctx, address, headers, &published); err != nil {
		return Release{}, err
	}

	var newest Release
	for _, each := range published {
		release, isUsable := project.read(each)
		if isUsable && (newest.Version == "" || Compare(release.Version, newest.Version) > 0) {
			newest = release
		}
	}
	if newest.Version == "" {
		return Release{}, fmt.Errorf("%s has no release that can be used", project.Repository)
	}
	return newest, nil
}

func (project GitHub) read(release gitHubRelease) (Release, bool) {
	if release.IsDraft || release.IsTrial || !IsNumbered(release.Version) ||
		!strings.HasPrefix(release.Version, project.Series) {
		return Release{}, false
	}
	file := strings.ReplaceAll(project.File, "{version}", release.Version)
	for _, asset := range release.Assets {
		if asset.Name == file {
			return Release{
				Version: release.Version, Published: release.Published, source: asset.URL, hash: asset.Digest,
			}, true
		}
	}
	return Release{}, false
}

// Fetch saves the file in the folder, under the given name.
func (project GitHub) Fetch(ctx context.Context, release Release, folder, name string) error {
	return download(ctx, release.source, nil, release.hash, filepath.Join(folder, name))
}
