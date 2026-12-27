package pages

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	assetAddress = regexp.MustCompile(`"(/assets/[^"]+)"`)
	importedFile = regexp.MustCompile(`from "([^"]+)"`)
)

func TestPagesLoadFilesOfTheirOwnEdition(t *testing.T) {
	mux := http.NewServeMux()
	AddAssets(mux)

	for name, page := range map[string]http.HandlerFunc{"public": Public, "admin": Admin} {
		answer := httptest.NewRecorder()
		page(answer, httptest.NewRequest(http.MethodGet, "/", nil))
		if caching := answer.Header().Get("Cache-Control"); caching != askEveryTime {
			t.Errorf("the %s page is kept: %q", name, caching)
		}

		addresses := assetAddress.FindAllStringSubmatch(answer.Body.String(), -1)
		if len(addresses) == 0 {
			t.Fatalf("the %s page loads no files", name)
		}
		for _, address := range addresses {
			checkKeptFile(t, mux, address[1])
		}
	}
}

func checkKeptFile(t *testing.T, mux *http.ServeMux, address string) {
	t.Helper()
	if !strings.HasPrefix(address, "/assets/"+edition+"/") {
		t.Errorf("%s stays the same after an update", address)
	}
	file := httptest.NewRecorder()
	mux.ServeHTTP(file, httptest.NewRequest(http.MethodGet, address, nil))
	if file.Code != http.StatusOK || file.Header().Get("Cache-Control") != keepForGood {
		t.Errorf("%s answers %d, caching %q", address, file.Code, file.Header().Get("Cache-Control"))
	}
}

func TestScriptsImportFromTheirOwnEdition(t *testing.T) {
	for _, name := range assets {
		for _, imported := range importedFile.FindAllStringSubmatch(string(readFile(name)), -1) {
			file, isBeside := strings.CutPrefix(imported[1], "./")
			if !isBeside {
				t.Errorf("%s imports %s, which stays the same after an update", name, imported[1])
				continue
			}
			if !slices.Contains(assets, file) {
				t.Errorf("%s imports %s, which isn't served", name, file)
			}
		}
	}
}

func TestLogoKeepsItsAddress(t *testing.T) {
	mux := http.NewServeMux()
	AddAssets(mux)

	logo := httptest.NewRecorder()
	mux.ServeHTTP(logo, httptest.NewRequest(http.MethodGet, "/assets/logo.svg", nil))
	if logo.Code != http.StatusOK || logo.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("answers %d, %q", logo.Code, logo.Header().Get("Content-Type"))
	}
}
