// Package httpx holds the API's HTTP plumbing: one JSON error shape, body
// decoding, and the middleware every request passes through.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

// MaxBodyBytes caps every request body.
const MaxBodyBytes = 1 << 20

// Error is an error the client is meant to see. Code is stable and
// machine-readable; Message is written for a person.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// E builds an Error.
func E(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Invalid is a 400 for a request that fails validation.
func Invalid(message string) *Error {
	return E(http.StatusBadRequest, "invalid_request", message)
}

var (
	ErrNotFound        = E(http.StatusNotFound, "not_found", "We couldn't find that.")
	ErrUnauthenticated = E(http.StatusUnauthorized, "unauthenticated", "Please log in to continue.")
	ErrForbidden       = E(http.StatusForbidden, "forbidden", "You don't have access to that.")
	errInternal        = E(http.StatusInternalServerError, "internal", "Something went wrong on our side. Please try again.")
	errClientClosed    = E(StatusClientClosedRequest, "client_closed_request", "The request was cancelled.")
)

// StatusClientClosedRequest is nginx's non-standard 499: the client went
// away before the reply was ready.
const StatusClientClosedRequest = 499

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// WriteError writes err in the API's error shape. Errors that are not an
// *Error are logged with the request id and reported as a generic 500, so
// internal details never reach the client.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *Error
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		// The client hung up (a closed tab, an aborted fetch), so nobody
		// reads this reply. It is not a server fault: keep it out of the
		// error logs, and record it with nginx's 499 in the access log.
		Logger(r.Context()).Info("client closed the request", "error", err.Error())
		apiErr = errClientClosed
	} else if !errors.As(err, &apiErr) {
		Logger(r.Context()).Error("request failed", "error", err.Error())
		apiErr = errInternal
	}
	WriteJSON(w, apiErr.Status, apiErr)
}

// DecodeJSON reads a single JSON object from the body into dst, rejecting
// unknown fields, trailing data and non-JSON content types.
func DecodeJSON(r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || mediaType != "application/json" {
			return E(http.StatusUnsupportedMediaType, "unsupported_media_type", "Send the request body as application/json.")
		}
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return E(http.StatusBadRequest, "invalid_json", "The request body must hold a single JSON object.")
	}
	return nil
}

func decodeError(err error) error {
	var maxErr *http.MaxBytesError
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &maxErr):
		return E(http.StatusRequestEntityTooLarge, "payload_too_large", "The request body is too large.")
	case errors.Is(err, io.EOF):
		return E(http.StatusBadRequest, "invalid_json", "The request body is empty.")
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		return E(http.StatusBadRequest, "invalid_json", "The request body is not valid JSON.")
	case errors.As(err, &typeErr):
		return E(http.StatusBadRequest, "invalid_json", fmt.Sprintf("The field %q has the wrong type.", typeErr.Field))
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		field := strings.TrimPrefix(err.Error(), "json: unknown field ")
		return E(http.StatusBadRequest, "invalid_json", fmt.Sprintf("The field %s is not recognised.", field))
	default:
		return E(http.StatusBadRequest, "invalid_json", "The request body could not be read.")
	}
}
