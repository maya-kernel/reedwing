package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBothPagesShareOneAddress(t *testing.T) {
	service, err := openService(environment{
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
		recorder := httptest.NewRecorder()
		service.handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, address, nil))
		if recorder.Code != want.code || !strings.Contains(recorder.Body.String(), want.text) {
			t.Errorf("%s answered %d without %q", address, recorder.Code, want.text)
		}
	}
}
