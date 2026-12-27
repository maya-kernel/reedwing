package releases

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func hashOf(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// serve answers each path with its content.
func serve(t *testing.T, contents map[string][]byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		content, isThere := contents[request.URL.Path]
		if !isThere {
			http.NotFound(writer, request)
			return
		}
		writer.Write(content)
	}))
	t.Cleanup(server.Close)
	return server
}

func asJSON(t *testing.T, value any) []byte {
	t.Helper()
	content, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestCompare(t *testing.T) {
	for _, test := range []struct {
		left, right string
		want        int
	}{
		{"4.10.0", "4.9.1", 1},
		{"2026.12.12", "2026.12.12", 0},
		{"1.18.2", "1.18.2.1", -1},
		{"20261215.060650", "20261215.060651", -1},
		{"20270101.000000", "20261231.235959", 1},
	} {
		if got := Compare(test.left, test.right); got != test.want {
			t.Errorf("%s and %s gave %d", test.left, test.right, got)
		}
	}
}

func TestIsNumbered(t *testing.T) {
	for version, want := range map[string]bool{
		"4.3.0": true, "2026.12.12": true, "20261215.060650": true,
		"": false, "4": false, "v4.3.0": false, "4.3.0-rc.1": false, "../4.3": false, "4.3.0\n": false,
	} {
		if IsNumbered(version) != want {
			t.Errorf("%q should be %t", version, want)
		}
	}
}

func TestGitHubPicksTheNewestInTheSeries(t *testing.T) {
	file := []byte("the program")
	assets := func(version, address string) []map[string]string {
		name := "Program-" + version + ".jar"
		return []map[string]string{{"name": name, "browser_download_url": address, "digest": hashOf(file)}}
	}
	files := serve(t, map[string][]byte{"/file": file})
	api := serve(t, map[string][]byte{"/repos/someone/program/releases": asJSON(t, []map[string]any{
		{"tag_name": "5.0.0", "assets": assets("5.0.0", files.URL+"/file")},
		{"tag_name": "4.4.0-rc.1", "assets": assets("4.4.0-rc.1", files.URL+"/file")},
		{"tag_name": "4.5.0", "prerelease": true, "assets": assets("4.5.0", files.URL+"/file")},
		{"tag_name": "4.6.0", "draft": true, "assets": assets("4.6.0", files.URL+"/file")},
		{"tag_name": "4.7.0"},
		{"tag_name": "4.9.0", "assets": assets("4.9.0", files.URL+"/file")},
		{"tag_name": "4.10.0", "published_at": "2026-12-12T00:10:37Z", "assets": assets("4.10.0", files.URL+"/file")},
	})})

	project := GitHub{API: api.URL, Repository: "someone/program", File: "Program-{version}.jar", Series: "4."}
	release, err := project.Newest(t.Context())
	if err != nil || release.Version != "4.10.0" || release.Published.Day() != 12 {
		t.Fatalf("found %+v, %v", release, err)
	}

	folder := t.TempDir()
	if err := project.Fetch(t.Context(), release, folder, "saved.jar"); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(filepath.Join(folder, "saved.jar")); err != nil || !bytes.Equal(saved, file) {
		t.Fatalf("saved %q, %v", saved, err)
	}

	for name, hash := range map[string]string{"another file's": hashOf([]byte("other")), "none": ""} {
		release.hash = hash
		if err := project.Fetch(t.Context(), release, folder, "saved.jar"); !errors.Is(err, ErrHash) {
			t.Errorf("accepted a download with %s fingerprint: %v", name, err)
		}
	}
}

func TestNewestOnPyPI(t *testing.T) {
	server := serve(t, map[string][]byte{"/json": []byte(`{"info":{"version":"2026.12.12"},
		"urls":[{"upload_time_iso_8601":"2026-12-12T23:40:01.123456Z"}]}`)})
	release, err := NewestOnPyPI(t.Context(), server.URL+"/json")
	if err != nil || release.Version != "2026.12.12" || release.Published.Hour() != 23 {
		t.Errorf("found %+v, %v", release, err)
	}
}

// layer packs files the way an image does.
func layer(t *testing.T, entries ...tar.Header) []byte {
	t.Helper()
	var packed bytes.Buffer
	zipped := gzip.NewWriter(&packed)
	archive := tar.NewWriter(zipped)
	for _, entry := range entries {
		content := []byte("content of " + entry.Name)
		if entry.Typeflag == tar.TypeReg {
			entry.Size = int64(len(content))
		}
		if err := archive.WriteHeader(&entry); err != nil {
			t.Fatal(err)
		}
		if entry.Typeflag == tar.TypeReg {
			if _, err := archive.Write(content); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(archive.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return packed.Bytes()
}

func file(name string, mode int64) tar.Header {
	return tar.Header{Name: name, Mode: mode, Typeflag: tar.TypeReg}
}

func TestImage(t *testing.T) {
	config := []byte(`{"created":"2026-12-15T06:06:50.01Z"}`)
	system := layer(t, file("etc/passwd", 0o644), file("apple/pie", 0o644))
	program := layer(t,
		file("app/server", 0o755), file("./app/docs/index.html", 0o600), file("app/../../outside", 0o644),
		tar.Header{Name: "app/link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	content := asJSON(t, map[string]any{
		"config": map[string]string{"digest": hashOf(config)},
		"layers": []map[string]string{{"digest": hashOf(system)}, {"digest": hashOf(program)}},
	})
	platform := func(architecture string) map[string]string {
		return map[string]string{"os": "linux", "architecture": architecture}
	}
	index := asJSON(t, map[string]any{"manifests": []map[string]any{
		{"digest": hashOf([]byte("other")), "platform": platform("s390x")},
		{"digest": hashOf(content), "platform": platform(runtime.GOARCH)},
	}})
	contents := map[string][]byte{
		"/token":                      []byte(`{"token":"for everyone"}`),
		"/v2/some/app/manifests/main": index,
		"/v2/some/app/manifests/" + hashOf(content): content,
		"/v2/some/app/blobs/" + hashOf(config):      config,
		"/v2/some/app/blobs/" + hashOf(system):      system,
		"/v2/some/app/blobs/" + hashOf(program):     program,
	}
	image := Image{Registry: serve(t, contents).URL, Repository: "some/app", Tag: "main"}

	release, err := image.Newest(t.Context())
	if err != nil || release.Version != "20261215.060650" {
		t.Fatalf("found %+v, %v", release, err)
	}

	folder := t.TempDir()
	if err := image.Fetch(t.Context(), release, folder, map[string]string{"app": "program"}); err != nil {
		t.Fatal(err)
	}
	var found []string
	err = filepath.WalkDir(folder, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			relative, _ := filepath.Rel(folder, path)
			found = append(found, filepath.ToSlash(relative))
		}
		return err
	})
	if err != nil || fmt.Sprint(found) != "[program/docs/index.html program/server]" {
		t.Fatalf("unpacked %v, %v", found, err)
	}

	contents["/v2/some/app/blobs/"+hashOf(program)] = layer(t, file("app/server", 0o755))
	if err := image.Fetch(t.Context(), release, t.TempDir(), map[string]string{"app": ""}); !errors.Is(err, ErrHash) {
		t.Errorf("accepted a changed layer: %v", err)
	}
}
