package validate

import (
	"errors"
	"slices"
	"testing"

	"github.com/naufalatha/nauron/core/response"
)

func TestStruct(t *testing.T) {
	type req struct {
		Email string `json:"email" validate:"required,email"`
		Name  string `json:"name" validate:"max=3"`
	}
	cases := []struct {
		in   req
		want string // "" = valid
	}{
		{req{Email: "a@b.co", Name: "abc"}, ""},
		{req{Name: "abcd"}, "email: required; name: max=3"},
		{req{Email: "nope"}, "email: email"},
	}
	for _, tc := range cases {
		err := Struct(&tc.in)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%+v: %v", tc.in, err)
			}
			continue
		}
		var e *response.Error
		if !errors.As(err, &e) || e.Status != 400 || e.Message != tc.want {
			t.Errorf("%+v: got %v, want 400 %q", tc.in, err, tc.want)
		}
	}
	var e *response.Error
	if !errors.As(Struct(&req{Name: "abcd"}), &e) || !slices.Equal(e.Fields, []response.FieldError{
		{Field: "email", Rule: "required"}, {Field: "name", Rule: "max", Param: "3"},
	}) {
		t.Errorf("fields = %+v", e)
	}
	if err := Struct(42); err == nil || errors.As(err, &e) {
		t.Errorf("non-struct: got %v, want a plain error", err)
	}
}
