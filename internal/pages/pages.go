// Package pages holds the web pages and sends them to browsers.
package pages

import (
	"embed"
	"net/http"
)

// The pages only use their own files, so nothing from elsewhere can run in them.
const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

//go:embed files
var files embed.FS

var assets = []string{
	"style.css", "public.css", "public.js", "choices.js",
	"admin.css", "admin.js", "youtube.js", "tidal.js", "api.js",
	"outside.css", "outside.js", "outside-page.js", "names.js", "logo.svg",
}

// Public sends the page where people make and change their link.
func Public(writer http.ResponseWriter, request *http.Request) {
	send(writer, request, "public.html")
}

// Admin sends the page for the person who runs Reedwing.
func Admin(writer http.ResponseWriter, request *http.Request) {
	send(writer, request, "admin.html")
}

// AddAssets serves the files the pages use.
func AddAssets(mux *http.ServeMux) {
	for _, name := range assets {
		mux.HandleFunc("GET /assets/"+name, func(writer http.ResponseWriter, request *http.Request) {
			send(writer, request, name)
		})
	}
}

func send(writer http.ResponseWriter, request *http.Request, name string) {
	headers := writer.Header()
	headers.Set("Content-Security-Policy", contentPolicy)
	headers.Set("X-Content-Type-Options", "nosniff")
	// A link's address holds its key.
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", "no-cache")
	http.ServeFileFS(writer, request, files, "files/"+name)
}
