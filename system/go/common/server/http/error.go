package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"weather-station/common/errs"
)

// ReadBody reads the full request body, mapping oversized bodies to 413 and other read errors to 400.
func ReadBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return nil, errs.Wrap(errs.CodeResourceExhausted, "request body too large", err)
		}
		return nil, errs.Wrap(errs.CodeInvalidArgument, "failed to read body", err)
	}
	return body, nil
}

// DecodeJSON decodes a JSON request body into dst, mapping oversized bodies to 413 and decode errors to 400.
func DecodeJSON(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return errs.Wrap(errs.CodeResourceExhausted, "request body too large", err)
		}
		return errs.Wrap(errs.CodeInvalidArgument, "invalid json payload", err)
	}
	return nil
}

// WriteError writes an errs-coded response to w, falling back to 500 for other errors.
func WriteError(w http.ResponseWriter, err error) {
	code, msg := errs.ToHTTP(err)
	http.Error(w, msg, code)
}
