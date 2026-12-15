package server

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestRunShutdownRunsClosers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	var order []int
	err := Run(ctx, &http.Server{Addr: "127.0.0.1:0"},
		func() error { order = append(order, 1); return nil },
		func() error { order = append(order, 2); return nil })
	if err != nil {
		t.Fatalf("Run = %v", err)
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("closers ran %v", order)
	}
}

func TestRunListenError(t *testing.T) {
	closed := false
	err := Run(context.Background(), &http.Server{Addr: "bad:addr:x"}, func() error { closed = true; return nil })
	if err == nil || !closed {
		t.Fatalf("err=%v closed=%v", err, closed)
	}
}
