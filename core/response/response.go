// Package response is the single JSON envelope every service returns, framework-neutral.
//
//	{"success":true,"code":"OK","message":"success","data":{...},"meta":{...},"request_id":"..."}
//
// Handlers return the adapter's writer on success (fiberx.OK, httpx.OK, ginx.OK) and an
// *Error on failure, e.g. response.NotFound("user not found"); the adapter turns it into the
// envelope.
package response

import (
	"errors"
	"net/http"
)

// Body is the standard response envelope.
type Body struct {
	Success   bool         `json:"success"`
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Data      any          `json:"data,omitempty"`
	Meta      *Meta        `json:"meta,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"` // which fields failed validation, for a 400
}

// FieldError is one failed validation rule, e.g. {"field":"name","rule":"max","param":"100"}.
// Field is the name the client sent (the json tag).
type FieldError struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
	Param string `json:"param,omitempty"`
}

// Meta carries pagination info for list endpoints.
type Meta struct {
	Page    int   `json:"page"`
	PerPage int   `json:"per_page"`
	Total   int64 `json:"total"`
}

// Error is an error that knows its HTTP status and machine-readable code.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  []FieldError // sent to the client as "errors"
	Err     error        // optional cause, logged but never sent to the client
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// Wrap attaches a cause to the error (kept for logs, hidden from clients).
func (e *Error) Wrap(err error) *Error { cp := *e; cp.Err = err; return &cp }

// NewError builds a custom error, e.g. NewError(422, "INSUFFICIENT_BALANCE", "balance too low").
func NewError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func BadRequest(msg string) *Error   { return NewError(http.StatusBadRequest, "BAD_REQUEST", msg) }
func Unauthorized(msg string) *Error { return NewError(http.StatusUnauthorized, "UNAUTHORIZED", msg) }
func Forbidden(msg string) *Error    { return NewError(http.StatusForbidden, "FORBIDDEN", msg) }
func NotFound(msg string) *Error     { return NewError(http.StatusNotFound, "NOT_FOUND", msg) }
func Conflict(msg string) *Error     { return NewError(http.StatusConflict, "CONFLICT", msg) }
func Internal(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: "internal server error", Err: err}
}

// From converts any error into *Error: an *Error (anywhere in the chain) is returned as is,
// anything else becomes a 500 with a generic message so internals never leak to clients.
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal(err)
}
