package ginx_test

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/http/ginx"
	"github.com/naufalatha/nauron/internal/httpcore/httpcoretest"
)

func TestContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	httpcoretest.Contract(t, func(log *slog.Logger) httpcoretest.App {
		e := gin.New()
		ginx.Setup(e, log)
		e.GET("/items/:id", func(c *gin.Context) { ginx.OK(c, gin.H{"id": c.Param("id")}) })
		e.GET("/list", func(c *gin.Context) {
			ginx.List(c, []int{1, 2}, response.Meta{Page: 1, PerPage: 10, Total: 2})
		})
		e.GET("/boom", func(*gin.Context) { panic("boom") })
		e.GET("/fail", func(c *gin.Context) { ginx.Fail(c, errors.New("db down")) })
		e.GET("/me", ginx.AuthUser(), func(c *gin.Context) { ginx.OK(c, "me") })
		e.POST("/items", func(c *gin.Context) {
			var it httpcoretest.Item
			if err := ginx.Bind(c, &it); err != nil {
				ginx.Fail(c, err)
				return
			}
			ginx.Created(c, it)
		})
		return httpcoretest.App{
			ItemRoute: "/items/:id",
			Do: func(req *http.Request) *http.Response {
				w := httptest.NewRecorder()
				e.ServeHTTP(w, req)
				return w.Result()
			},
		}
	})
}
