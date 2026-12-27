package releases

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// BuiltFormat turns the time an image was built into a version.
	BuiltFormat = "20060102.150405"

	manifestTypes = "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, " +
		"application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"
	maxUnpackedBytes = 1 << 30
	layerFile        = "layer"
)

// Image is a container image. Only files are taken out of it: running it as a container
// would need control over Docker, and so over the whole computer.
type Image struct {
	// Registry is where it is published, such as https://ghcr.io.
	Registry   string
	Repository string
	Tag        string
}

type descriptor struct {
	Digest   string `json:"digest"`
	Platform struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
	} `json:"platform"`
}

type manifest struct {
	Manifests []descriptor `json:"manifests"`
	Config    descriptor   `json:"config"`
	Layers    []descriptor `json:"layers"`
}

// Newest finds the image that the tag stands for now. Its version is when it was built.
func (image Image) Newest(ctx context.Context) (Release, error) {
	headers, err := image.signIn(ctx)
	if err != nil {
		return Release{}, err
	}
	var index manifest
	digest, err := askJSON(ctx, image.address("manifests", image.Tag), headers, &index)
	if err != nil {
		return Release{}, err
	}
	content := index
	if len(index.Manifests) > 0 {
		if digest, err = digestForThisComputer(index.Manifests); err != nil {
			return Release{}, err
		}
		if content, err = image.manifest(ctx, headers, digest); err != nil {
			return Release{}, err
		}
	}

	var config struct {
		Created time.Time `json:"created"`
	}
	hash, err := askJSON(ctx, image.address("blobs", content.Config.Digest), headers, &config)
	if err != nil {
		return Release{}, err
	}
	if hash != content.Config.Digest || config.Created.IsZero() {
		return Release{}, ErrHash
	}
	return Release{Version: config.Created.UTC().Format(BuiltFormat), Published: config.Created, hash: digest}, nil
}

// Fetch unpacks some of the image's folders. The map says where each one goes.
func (image Image) Fetch(ctx context.Context, release Release, folder string, places map[string]string) error {
	headers, err := image.signIn(ctx)
	if err != nil {
		return err
	}
	content, err := image.manifest(ctx, headers, release.hash)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()

	layerPath := filepath.Join(folder, layerFile)
	defer os.Remove(layerPath)
	unpacked := &unpacking{root: root, places: places, bytesLeft: maxUnpackedBytes}
	for _, layer := range content.Layers {
		if err := download(ctx, image.address("blobs", layer.Digest), headers, layer.Digest, layerPath); err != nil {
			return err
		}
		if err := unpacked.addLayer(layerPath); err != nil {
			return fmt.Errorf("unpack %s: %w", image.Repository, err)
		}
	}
	return nil
}

func (image Image) manifest(ctx context.Context, headers http.Header, digest string) (manifest, error) {
	var found manifest
	hash, err := askJSON(ctx, image.address("manifests", digest), headers, &found)
	if err == nil && hash != digest {
		err = ErrHash
	}
	return found, err
}

func (image Image) address(kind, name string) string {
	return image.Registry + "/v2/" + image.Repository + "/" + kind + "/" + name
}

// signIn gets the pass that the registry gives to everyone.
func (image Image) signIn(ctx context.Context) (http.Header, error) {
	var answer struct {
		Token string `json:"token"`
	}
	question := url.Values{"scope": {"repository:" + image.Repository + ":pull"}}
	if _, err := askJSON(ctx, image.Registry+"/token?"+question.Encode(), nil, &answer); err != nil {
		return nil, err
	}
	return http.Header{"Authorization": {"Bearer " + answer.Token}, "Accept": {manifestTypes}}, nil
}

func digestForThisComputer(manifests []descriptor) (string, error) {
	for _, each := range manifests {
		if each.Platform.OS == "linux" && each.Platform.Architecture == runtime.GOARCH {
			return each.Digest, nil
		}
	}
	return "", errors.New("there is no image for this kind of computer")
}

// unpacking puts the layers of an image on top of each other. The root keeps every file
// inside its folder, whatever its name says.
type unpacking struct {
	root      *os.Root
	places    map[string]string
	bytesLeft int64
}

func (unpacking *unpacking) addLayer(layerPath string) error {
	file, err := os.Open(layerPath)
	if err != nil {
		return err
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer unzipped.Close()

	entries := tar.NewReader(unzipped)
	for {
		entry, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if place, isWanted := unpacking.placeOf(entry); isWanted {
			if err := unpacking.save(entries, place, entry.FileInfo().Mode()); err != nil {
				return err
			}
		}
	}
}

func (unpacking *unpacking) placeOf(entry *tar.Header) (string, bool) {
	if entry.Typeflag != tar.TypeReg {
		return "", false
	}
	name := strings.TrimPrefix(path.Clean("/"+entry.Name), "/")
	for from, to := range unpacking.places {
		if rest, isInside := strings.CutPrefix(name, from+"/"); isInside {
			return path.Join(to, rest), true
		}
	}
	return "", false
}

func (unpacking *unpacking) save(content io.Reader, place string, mode os.FileMode) error {
	if err := unpacking.root.MkdirAll(path.Dir(place), 0o755); err != nil {
		return err
	}
	// The helpers run as other users, who may read and run the files but not change them.
	allowed := os.FileMode(0o644)
	if mode&0o111 != 0 {
		allowed = 0o755
	}
	file, err := unpacking.root.OpenFile(place, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, allowed)
	if err != nil {
		return err
	}
	size, copyErr := io.Copy(file, io.LimitReader(content, unpacking.bytesLeft+1))
	unpacking.bytesLeft -= size
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return err
	}
	if unpacking.bytesLeft < 0 {
		return errors.New("it is too big")
	}
	return nil
}
