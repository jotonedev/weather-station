package nodes

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
)

const csrfCookieName = "station_csrf"

// csrfTokenBytes is the number of random bytes behind every CSRF token.
const csrfTokenBytes = 32

// newCSRFToken returns 32 random bytes as a hex string.
func newCSRFToken() (string, error) {
	buf := make([]byte, csrfTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// validCSRFToken reports whether value has the shape of a token produced by
// newCSRFToken.
func validCSRFToken(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == csrfTokenBytes
}

// setCSRFToken writes the CSRF cookie, marking it Secure when the request
// arrives over TLS or through an HTTPS reverse proxy.
func setCSRFToken(w http.ResponseWriter, r *http.Request, token string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	//nolint:gosec // Secure is set conditionally so plain-HTTP LAN deployments keep working.
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/nodes",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// requestHasValidCSRF reports whether the form token matches the cookie using
// the double-submit pattern. Validating the hidden field against the cookie
// stops other origins from submitting the delete form. The token is read from
// the request body only so a query string cannot carry it.
func requestHasValidCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(csrfCookieName)
	if err != nil {
		return false
	}
	formToken := r.PostFormValue("csrf_token")
	if formToken == "" || cookie.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(formToken), []byte(cookie.Value)) == 1
}
