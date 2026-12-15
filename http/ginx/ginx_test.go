package ginx_test

import (
	"bytes"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/naufalatha/nauron/http/ginx"
)

func TestPanicAfterWrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.DiscardHandler)) })

	e := gin.New()
	ginx.Setup(e, slog.Default())
	e.GET("/x", func(c *gin.Context) {
		c.String(200, "x")
		panic("late")
	})
	w := httptest.NewRecorder()
	e.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if w.Code != 200 || w.Body.String() != "x" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	if !strings.Contains(logs.String(), `"msg":"panic"`) {
		t.Fatalf("panic not logged: %s", logs.String())
	}
}
