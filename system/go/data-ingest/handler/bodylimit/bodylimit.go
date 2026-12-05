package bodylimit

import (
	"errors"
	"net/http"
)

// IsBodyTooLarge reports whether err came from http.MaxBytesReader.
func IsBodyTooLarge(err error) bool {
	var maxBytesError *http.MaxBytesError
	return errors.As(err, &maxBytesError)
}
