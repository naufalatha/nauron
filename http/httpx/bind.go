package httpx

import (
	"net/http"

	"github.com/naufalatha/nauron/internal/httpcore"
)

// Bind decodes the JSON request body into v and checks its `validate` tags
// (github.com/go-playground/validator). A body that is missing, not JSON or malformed is a
// 400 "invalid request body", one over 4 MB a 413; a failed rule is a 400 listing the
// fields. Pass the error to Fail.
func Bind(r *http.Request, v any) error { return httpcore.BindJSON(r, v) }
