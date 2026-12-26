// Package reply reads JSON requests and writes JSON answers.
package reply

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// MaxRequestBytes is more than any request to Reedwing needs.
const MaxRequestBytes = 16 << 10

// Read fills value from the request. When it can't, it answers with an error and
// returns false.
func Read(writer http.ResponseWriter, request *http.Request, value any) bool {
	body := http.MaxBytesReader(writer, request.Body, MaxRequestBytes)
	if err := json.NewDecoder(body).Decode(value); err != nil {
		Error(writer, http.StatusBadRequest, "invalid_body", "The request must be a JSON object.")
		return false
	}
	return true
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
