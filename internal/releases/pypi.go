package releases

import (
	"context"
	"errors"
	"time"
)

// NewestOnPyPI finds the last release of a Python package. pip downloads it.
func NewestOnPyPI(ctx context.Context, address string) (Release, error) {
	var answer struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
		Files []struct {
			Uploaded time.Time `json:"upload_time_iso_8601"`
		} `json:"urls"`
	}
	if _, err := askJSON(ctx, address, nil, &answer); err != nil {
		return Release{}, err
	}
	if !IsNumbered(answer.Info.Version) || len(answer.Files) == 0 {
		return Release{}, errors.New("the package index sent a version that makes no sense")
	}
	return Release{Version: answer.Info.Version, Published: answer.Files[0].Uploaded}, nil
}
