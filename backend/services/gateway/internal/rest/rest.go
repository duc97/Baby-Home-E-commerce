// Package rest is the project's REST envelope {success, data, error, meta} (docs/backend-plan.html §3.1) and the request
// checks every REST handler of the gateway shares: a JSON body of bounded size and the browser's Sec-Fetch-Site.
package rest

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

// Envelope is the body of every JSON answer.
type Envelope struct {
	Success bool   `json:"success"`
	Data    any    `json:"data"`
	Error   *Error `json:"error"`
	Meta    any    `json:"meta"`
}

// Error is a machine-readable code and a fixed message that never repeats what the client sent.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Write sends body with status.
func Write(w http.ResponseWriter, status int, body Envelope) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// OK answers 200 with data.
func OK(w http.ResponseWriter, data any) {
	Write(w, http.StatusOK, Envelope{Success: true, Data: data})
}

// Fail answers status with one code and one fixed message.
func Fail(w http.ResponseWriter, status int, code, message string) {
	Write(w, status, Envelope{Error: &Error{Code: code, Message: message}})
}

// Decode reads one JSON object of at most limit bytes into v, unknown fields refused, or answers 415, 413 or 400 itself.
func Decode(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	if !IsJSON(w, r) {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil { // nothing may follow the object
		if _, e := dec.Token(); !errors.Is(e, io.EOF) {
			err = errors.New("trailing data")
			if e != nil {
				err = e
			}
		}
	}
	return BodyOK(w, err)
}

// IsJSON answers 415 unless the request says it is application/json.
func IsJSON(w http.ResponseWriter, r *http.Request) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		Fail(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Send application/json.")
		return false
	}
	return true
}

// BodyOK is true when reading the body went well; else it answers 413 or 400 itself.
func BodyOK(w http.ResponseWriter, err error) bool {
	var tooLarge *http.MaxBytesError
	switch {
	case err == nil:
		return true
	case errors.As(err, &tooLarge):
		Fail(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "The request is too large.")
	default:
		Fail(w, http.StatusBadRequest, "INVALID_REQUEST", "The request is not valid.")
	}
	return false
}

// FetchSite answers 403 itself when a browser says the call is not same-origin; a client that sends no Sec-Fetch-Site
// passes unless strict (staff-api: only a current browser, on the admin app's own origin, may call it).
func FetchSite(w http.ResponseWriter, r *http.Request, strict bool) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "same-origin" && (strict || site != "") {
		Fail(w, http.StatusForbidden, "FORBIDDEN", "Not allowed from here.")
		return false
	}
	return true
}
