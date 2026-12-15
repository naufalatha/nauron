// Package requestctx carries per-request values (request id, user id, language) in a
// context.Context, so services and repositories never read HTTP headers.
//
// Every nauron HTTP adapter (fiberx, httpx, ginx) fills it from the X-Request-ID, X-User-ID
// and Accept-Language headers. Workers and tests set it themselves with With.
package requestctx

import (
	"context"
	"strings"
)

// Values are the per-request values. Empty string = not provided.
type Values struct {
	RequestID string
	UserID    string // from X-User-ID, set by the API gateway after authentication
	Language  string // first tag of Accept-Language, e.g. "id-ID"
}

type key struct{}

// With returns ctx carrying v.
func With(ctx context.Context, v Values) context.Context {
	return context.WithValue(ctx, key{}, v)
}

// From returns the values in ctx, or zero Values when there are none.
func From(ctx context.Context) Values {
	v, _ := ctx.Value(key{}).(Values)
	return v
}

// Language returns the first language tag of an Accept-Language header:
// "id-ID,id;q=0.9,en;q=0.8" -> "id-ID", "*" or "" -> "".
//
// shortcut: takes the first tag, ignoring q-weights; clients list their preference first.
func Language(acceptLanguage string) string {
	tag, _, _ := strings.Cut(acceptLanguage, ",")
	tag, _, _ = strings.Cut(tag, ";")
	tag = strings.TrimSpace(tag)
	if tag == "*" {
		return ""
	}
	return tag
}
