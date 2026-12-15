package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/naufalatha/nauron/core/response"
)

func TestProbe(t *testing.T) {
	life, stop := context.WithCancel(context.Background())
	defer stop()
	var dbErr error
	p := New(life, map[string]Check{
		"db":    func(context.Context) error { return dbErr },
		"cache": func(context.Context) error { return nil },
	})
	get := func(path string) (int, response.Body) {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		var b response.Body
		if err := json.NewDecoder(w.Body).Decode(&b); err != nil {
			t.Fatal(err)
		}
		return w.Code, b
	}

	if code, b := get(ReadyPath); code != 200 || !b.Success || b.Data.(map[string]any)["db"] != "ok" {
		t.Fatalf("ready: %d %+v", code, b)
	}
	dbErr = errors.New("connection refused")
	if code, b := get(ReadyPath); code != 503 || b.Code != "NOT_READY" || b.Data.(map[string]any)["db"] != "down" || b.Data.(map[string]any)["cache"] != "ok" {
		t.Fatalf("db down: %d %+v", code, b)
	}
	dbErr = nil
	stop() // shutdown started
	if code, b := get(ReadyPath); code != 503 || b.Message != "shutting down" {
		t.Fatalf("shutting down: %d %+v", code, b)
	}
	if code, _ := get(LivePath); code != 200 {
		t.Fatalf("liveness must stay up while draining: %d", code)
	}
}
