package response

import (
	"errors"
	"testing"
)

func TestFrom(t *testing.T) {
	nf := NotFound("user not found")
	if got := From(nf); got != nf {
		t.Errorf("*Error not returned as is: %+v", got)
	}
	if got := From(Conflict("dup").Wrap(errors.New("pq: unique"))); got.Status != 409 || got.Message != "dup" {
		t.Errorf("wrapped: %+v", got)
	}
	got := From(errors.New("password=secret"))
	if got.Status != 500 || got.Code != "INTERNAL_ERROR" || got.Message != "internal server error" {
		t.Errorf("plain error: %+v", got)
	}
}
