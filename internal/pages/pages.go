// Package pages holds the web pages and sends them to browsers.
package pages

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"time"
)

// The pages only use their own files, so nothing from elsewhere can run in them.
const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

const (
	askEveryTime = "no-cache"
	keepForGood  = "public, max-age=31536000, immutable"
)

const editionLength = 12

//go:embed files
var files embed.FS

var assets = []string{
	"style.css", "public.css", "public.js", "choices.js",
	"admin.css", "admin.js", "youtube.js", "tidal.js", "api.js",
	"outside.css", "outside.js", "outside-page.js", "updates.js", "names.js", "dates.js", "logo.svg",
}

// edition is part of the addresses the pages load their files from, and changes when a file does.
// Some proxies let browsers keep files for hours, and a page must not get those of an older one.
var edition = findEdition()

var (
	publicPage = readPage("public.html")
	adminPage  = readPage("admin.html")
)

// Public sends the page where people make and change their link.
func Public(writer http.ResponseWriter, request *http.Request) {
	send(writer, request, "public.html", publicPage, askEveryTime)
}

// Admin sends the page for the person who runs Reedwing.
func Admin(writer http.ResponseWriter, request *http.Request) {
	send(writer, request, "admin.html", adminPage, askEveryTime)
}

// AddAssets serves the files the pages use. Each has a lasting address too, for players that
// show the logo.
func AddAssets(mux *http.ServeMux) {
	for _, name := range assets {
		content := readFile(name)
		mux.HandleFunc("GET /assets/"+name, func(writer http.ResponseWriter, request *http.Request) {
			send(writer, request, name, content, askEveryTime)
		})
		mux.HandleFunc("GET /assets/"+edition+"/"+name, func(writer http.ResponseWriter, request *http.Request) {
			send(writer, request, name, content, keepForGood)
		})
	}
}

func findEdition() string {
	hash := sha256.New()
	for _, name := range assets {
		hash.Write(readFile(name))
	}
	return hex.EncodeToString(hash.Sum(nil))[:editionLength]
}

func readPage(name string) []byte {
	return bytes.ReplaceAll(readFile(name), []byte(`"/assets/`), []byte(`"/assets/`+edition+`/`))
}

// readFile can only fail when a name in this package is wrong, which every test would show.
func readFile(name string) []byte {
	content, err := files.ReadFile("files/" + name)
	if err != nil {
		panic(err)
	}
	return content
}

func send(writer http.ResponseWriter, request *http.Request, name string, content []byte, caching string) {
	headers := writer.Header()
	headers.Set("Content-Security-Policy", contentPolicy)
	headers.Set("X-Content-Type-Options", "nosniff")
	// A link's address holds its key.
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", caching)
	http.ServeContent(writer, request, name, time.Time{}, bytes.NewReader(content))
}
