package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// HTTPError carries an HTTP status code and client-facing error message.
type HTTPError struct {
	Status  int
	Message string
	Err     error
}

// Error returns the underlying error message or the HTTP message.
func (e *HTTPError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Message
}

// Unwrap returns the wrapped error.
func (e *HTTPError) Unwrap() error {
	return e.Err
}

// ReadBody reads the full request body, mapping oversized bodies to 413 and other read errors to 400.
func ReadBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return nil, &HTTPError{
				Status:  http.StatusRequestEntityTooLarge,
				Message: "request body too large",
				Err:     err,
			}
		}
		return nil, &HTTPError{
			Status:  http.StatusBadRequest,
			Message: "failed to read body",
			Err:     err,
		}
	}
	return body, nil
}

// DecodeJSON decodes a JSON request body into dst, mapping oversized bodies to 413 and decode errors to 400.
func DecodeJSON(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return &HTTPError{
				Status:  http.StatusRequestEntityTooLarge,
				Message: "request body too large",
				Err:     err,
			}
		}
		return &HTTPError{
			Status:  http.StatusBadRequest,
			Message: "invalid json payload",
			Err:     err,
		}
	}
	return nil
}

// WriteError writes an HTTPError response to w, falling back to 500 for other errors.
func WriteError(w http.ResponseWriter, err error) {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		http.Error(w, httpErr.Message, httpErr.Status)
		return
	}
	http.Error(w, "internal server error", http.StatusInternalServerError)
}
