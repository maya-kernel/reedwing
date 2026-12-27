// Package reply reads JSON requests and writes JSON answers.
package reply

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// MaxRequestBytes is more than any request to Reedwing needs.
const MaxRequestBytes = 16 << 10

const readTimeout = 10 * time.Second

// LimitReading ends requests that arrive slowly on purpose, to keep connections busy. It has to
// see every request: the server also waits for what a refused one still wants to send.
func LimitReading(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.ContentLength != 0 {
			setReadDeadline(writer, time.Now().Add(readTimeout))
		}
		next.ServeHTTP(writer, request)
	})
}

// Read fills value from the request. When it can't, it answers with an error and
// returns false.
func Read(writer http.ResponseWriter, request *http.Request, value any) bool {
	body := http.MaxBytesReader(writer, request.Body, MaxRequestBytes)
	if err := json.NewDecoder(body).Decode(value); err != nil {
		Error(writer, http.StatusBadRequest, "invalid_body", "The request must be a JSON object.")
		return false
	}
	// Everything is here now, and the answer may take longer.
	setReadDeadline(writer, time.Time{})
	return true
}

func setReadDeadline(writer http.ResponseWriter, deadline time.Time) {
	err := http.NewResponseController(writer).SetReadDeadline(deadline)
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		slog.Debug("could not limit how long a request may take", "error", err)
	}
}

// Error answers with a code for programs and a message for people.
func Error(writer http.ResponseWriter, status int, code, message string) {
	JSON(writer, status, map[string]string{"code": code, "message": message})
}

// JSON answers with a value.
func JSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		slog.Debug("the client left before the answer was sent", "error", err)
	}
}
