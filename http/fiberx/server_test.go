package fiberx

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/naufalatha/nauron/core/health"
)

func TestDecoratorOrder(t *testing.T) {
	var trail []string
	mark := func(name string) Handler {
		return func(next fiber.Handler) fiber.Handler {
			return func(c fiber.Ctx) error {
				trail = append(trail, name)
				return next(c)
			}
		}
	}
	srv := New(WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))), WithGlobalDecorator(mark("global")))
	api := srv.Group("/api", mark("group"))
	api.Group("/v1", mark("sub")).Handle(fiber.MethodGet, "/x", func(c fiber.Ctx) error {
		trail = append(trail, "handler")
		return nil
	}, mark("route1"), mark("route2")).Name("x")
	srv.Handle(fiber.MethodPost, "/root", func(c fiber.Ctx) error { return c.SendStatus(201) })

	if _, err := srv.App().Test(httptest.NewRequest("GET", "/api/v1/x", nil)); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(trail, ","); got != "global,group,sub,route1,route2,handler" {
		t.Fatalf("order = %s", got)
	}
	if srv.App().GetRoute("x").Path != "/api/v1/x" {
		t.Fatal("route name not set")
	}

	// sibling groups must not share decorators through a shared backing array
	trail = nil
	api.Group("/v2", mark("v2")).Handle(fiber.MethodGet, "/y", func(c fiber.Ctx) error { return nil })
	if _, err := srv.App().Test(httptest.NewRequest("GET", "/api/v2/y", nil)); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(trail, ","); got != "global,group,v2" {
		t.Fatalf("v2 order = %s", got)
	}

	resp, _ := srv.App().Test(httptest.NewRequest("POST", "/root", nil))
	if resp.StatusCode != 201 {
		t.Fatalf("root route: %d", resp.StatusCode)
	}
}

func TestReadiness(t *testing.T) {
	life, stop := context.WithCancel(context.Background())
	var logs bytes.Buffer
	probe := health.New(life, map[string]health.Check{"db": func(context.Context) error { return nil }})
	srv := New(WithLogger(slog.New(slog.NewJSONHandler(&logs, nil))), WithReadiness(probe))
	get := func() int {
		res, err := srv.App().Test(httptest.NewRequest("GET", "/ready", nil))
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	if got := get(); got != 200 {
		t.Fatalf("ready = %d", got)
	}
	stop()
	if got := get(); got != 503 {
		t.Fatalf("after shutdown = %d", got)
	}
	if logs.Len() != 0 {
		t.Fatalf("probes must not be access-logged: %s", logs.String())
	}
}
