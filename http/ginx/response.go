package ginx

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/naufalatha/nauron/core/requestctx"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/internal/httpcore"
)

// OK writes 200 with data.
func OK(c *gin.Context, data any) { write(c, http.StatusOK, data, nil) }

// Created writes 201 with data.
func Created(c *gin.Context, data any) { write(c, http.StatusCreated, data, nil) }

// List writes 200 with data and pagination meta.
func List(c *gin.Context, data any, meta response.Meta) { write(c, http.StatusOK, data, &meta) }

func write(c *gin.Context, status int, data any, meta *response.Meta) {
	c.JSON(status, httpcore.OKBody(data, meta, requestctx.From(c.Request.Context()).RequestID))
}

// Fail aborts with the error envelope: *response.Error keeps its status/code, anything else
// is a 500 with a generic message so internals never leak. A 5xx is logged (slog.Default)
// and recorded on the request span. Nothing is written if the response has already started.
func Fail(c *gin.Context, err error) {
	e := httpcore.Failure(c.Request.Context(), slog.Default(), err, c.Request.URL.Path)
	if c.Writer.Written() {
		c.Abort()
		return
	}
	c.AbortWithStatusJSON(e.Status, httpcore.ErrorBody(e, requestctx.From(c.Request.Context()).RequestID))
}

// Bind decodes the JSON request body into v and checks its `validate` tags
// (github.com/go-playground/validator, not gin's `binding` tags). A body that is missing,
// not JSON or malformed is a 400 "invalid request body", one over 4 MB a 413; a failed rule
// is a 400 listing the fields. Pass the error to Fail.
func Bind(c *gin.Context, v any) error { return httpcore.BindJSON(c.Request, v) }
