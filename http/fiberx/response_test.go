package fiberx_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/http/fiberx"
)

func TestEnvelope(t *testing.T) {
	srv := fiberx.New(fiberx.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	app := srv.App()
	app.Get("/ok", func(c *fiber.Ctx) error { return fiberx.OK(c, fiber.Map{"id": 1}) })
	app.Get("/missing", func(c *fiber.Ctx) error { return response.NotFound("user not found") })
	app.Get("/wrapped", func(c *fiber.Ctx) error {
		return response.Conflict("dup").Wrap(errors.New("pq: unique violation"))
	})
	app.Get("/boom", func(c *fiber.Ctx) error { return errors.New("db password=secret leaked?") })
	app.Get("/panic", func(c *fiber.Ctx) error { panic("oops") })

	cases := []struct {
		path    string
		status  int
		success bool
		code    string
		message string
	}{
		{"/ok", 200, true, "OK", "success"},
		{"/missing", 404, false, "NOT_FOUND", "user not found"},
		{"/wrapped", 409, false, "CONFLICT", "dup"},                      // cause hidden
		{"/boom", 500, false, "INTERNAL_ERROR", "internal server error"}, // raw error hidden
		{"/panic", 500, false, "INTERNAL_ERROR", "internal server error"},
		{"/no-such-route", 404, false, "NOT_FOUND", "Cannot GET /no-such-route"},
	}
	for _, tc := range cases {
		res, err := app.Test(httptest.NewRequest("GET", tc.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		var b response.Body
		if err := json.NewDecoder(res.Body).Decode(&b); err != nil {
			t.Fatalf("%s: decode: %v", tc.path, err)
		}
		if res.StatusCode != tc.status || b.Success != tc.success || b.Code != tc.code || b.Message != tc.message {
			t.Errorf("%s: got %d %+v, want %d success=%v code=%s msg=%q", tc.path, res.StatusCode, b, tc.status, tc.success, tc.code, tc.message)
		}
		if b.RequestID == "" {
			t.Errorf("%s: missing request_id", tc.path)
		}
	}
}
