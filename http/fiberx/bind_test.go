package fiberx

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/naufalatha/nauron/core/response"
)

func TestBind(t *testing.T) {
	type req struct {
		Email string `json:"email" validate:"required,email"`
		Name  string `json:"name" validate:"max=3"`
	}
	srv := New(WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	app := srv.App()
	app.Post("/", func(c *fiber.Ctx) error {
		var r req
		if err := Bind(c, &r); err != nil {
			return err
		}
		return OK(c, r)
	})

	cases := []struct {
		body, wantMsg string
		wantStatus    int
	}{
		{`{"email":"a@b.co","name":"abc"}`, "success", 200},
		{`{"name":"abcd"}`, "email: required; name: max=3", 400},
		{`{"email":"nope"}`, "email: email", 400},
		{`{bad json`, "invalid request body", 400},
	}
	for _, tc := range cases {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		res, err := app.Test(r)
		if err != nil {
			t.Fatal(err)
		}
		var body response.Body
		_ = json.NewDecoder(res.Body).Decode(&body)
		if res.StatusCode != tc.wantStatus || body.Message != tc.wantMsg {
			t.Errorf("%s: got %d %q, want %d %q", tc.body, res.StatusCode, body.Message, tc.wantStatus, tc.wantMsg)
		}
	}
}
