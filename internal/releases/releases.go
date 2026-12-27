// Package releases finds and downloads new versions of the programs Reedwing depends on.
package releases

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxAnswerBytes   = 8 << 20
	maxDownloadBytes = 400 << 20
	hashPrefix       = "sha256:"
)

var (
	// ErrHash means a download isn't the file its makers published.
	ErrHash = errors.New("the download doesn't match its fingerprint")

	numberedVersion = regexp.MustCompile(`^\d{1,8}(\.\d{1,8}){1,3}$`)
	hashPattern     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// Release is one version that can be downloaded.
type Release struct {
	// Version is also the name of its folder.
	Version   string
	Published time.Time
	// source is where the download is, and hash its fingerprint.
	source, hash string
}

// IsYoungerThan says whether a release came out that recently. The first days show whether
// something is wrong with it.
func (release Release) IsYoungerThan(age time.Duration) bool {
	return age > 0 && time.Since(release.Published) < age
}

// IsNumbered says whether a version looks like 4.3.0. Others are never used.
func IsNumbered(version string) bool {
	return numberedVersion.MatchString(version)
}

// Compare orders versions such as 2026.12.12 by their numbers.
func Compare(left, right string) int {
	return slices.CompareFunc(strings.Split(left, "."), strings.Split(right, "."), func(left, right string) int {
		leftNumber, _ := strconv.Atoi(left)
		rightNumber, _ := strconv.Atoi(right)
		return cmp.Compare(leftNumber, rightNumber)
	})
}

// download saves a file, unless its fingerprint is wrong.
func download(ctx context.Context, address string, headers http.Header, hash, path string) error {
	if !hashPattern.MatchString(hash) {
		return ErrHash
	}
	response, err := get(ctx, address, headers)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	seen := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, seen), io.LimitReader(response.Body, maxDownloadBytes+1))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return err
	}
	if size > maxDownloadBytes {
		return errors.New("the download is too big")
	}
	if hashPrefix+hex.EncodeToString(seen.Sum(nil)) != hash {
		return ErrHash
	}
	return nil
}

// askJSON reads an answer, and returns its fingerprint.
func askJSON(ctx context.Context, address string, headers http.Header, answer any) (hash string, err error) {
	response, err := get(ctx, address, headers)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(content, answer); err != nil {
		return "", fmt.Errorf("read the answer of %s: %w", response.Request.URL.Host, err)
	}
	sum := sha256.Sum256(content)
	return hashPrefix + hex.EncodeToString(sum[:]), nil
}

func get(ctx context.Context, address string, headers http.Header) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	request.Header.Set("User-Agent", "Reedwing")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%s answered %d", request.URL.Host, response.StatusCode)
	}
	return response, nil
}
