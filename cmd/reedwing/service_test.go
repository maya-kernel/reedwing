package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func openTestService(t *testing.T) *service {
	t.Helper()
	service, err := openService(environment{
		address:        "127.0.0.1:26800",
		publicAddress:  "http://127.0.0.1:26800",
		dataFolder:     t.TempDir(),
		cacheMegabytes: 1,
		lavalinkURL:    "http://127.0.0.1:1",
		ytdlpPath:      "no-such-program",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	return service
}

func (service *service) get(address string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, address, nil)
	request.Host = "127.0.0.1:26800"
	service.handler.ServeHTTP(recorder, request)
	return recorder
}

func TestBothPagesShareOneAddress(t *testing.T) {
	service := openTestService(t)
	for address, want := range map[string]struct {
		code int
		text string
	}{
		"/":                    {http.StatusOK, "<title>Reedwing admin</title>"},
		"/configure":           {http.StatusOK, "<title>Reedwing</title>"},
		"/assets/admin.js":     {http.StatusOK, "/admin/state"},
		"/manifest":            {http.StatusOK, `"contract":1`},
		"/admin/state":         {http.StatusUnauthorized, "no_account"},
		"/links/mine":          {http.StatusUnauthorized, "unauthorized"},
		"/wrong/manifest.json": {http.StatusUnauthorized, "unauthorized"},
		"/anything-else":       {http.StatusNotFound, ""},
	} {
		reply := service.get(address)
		if reply.Code != want.code || !strings.Contains(reply.Body.String(), want.text) {
			t.Errorf("%s answered %d without %q", address, reply.Code, want.text)
		}
	}
}

func TestTheManifestsLogoOpensWithoutAKey(t *testing.T) {
	service := openTestService(t)
	var manifest struct {
		Logo string `json:"logo"`
	}
	if err := json.Unmarshal(service.get("/manifest").Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}

	logo := service.get(manifest.Logo)
	if logo.Code != http.StatusOK || logo.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("%s answered %d as %q", manifest.Logo, logo.Code, logo.Header().Get("Content-Type"))
	}
}
