// Package header names the HTTP headers the services agree on.
package header

const (
	XRequestID     = "X-Request-ID"
	XUserID        = "X-User-ID" // set by the API gateway after authentication; the gateway must strip it from client requests
	AcceptLanguage = "Accept-Language"
)
