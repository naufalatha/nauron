// Package validate checks `validate` struct tags (github.com/go-playground/validator) and
// turns failures into a 400 *response.Error. The HTTP adapters' Bind use it; call Struct
// yourself for values filled from path or query parameters.
package validate

import (
	"errors"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/naufalatha/nauron/core/response"
)

var v = func() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	// report fields by the name the client sent ("name"), not the Go field name ("Name")
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		for _, tag := range []string{"json", "query", "params"} {
			if name, _, _ := strings.Cut(f.Tag.Get(tag), ","); name != "" && name != "-" {
				return name
			}
		}
		return f.Name
	})
	return v
}()

// Struct checks s's `validate` tags. The 400 lists the failed rules twice: in the message for
// people ("email: email; name: max=100") and in Fields for clients to map onto their form.
// A non-struct s is a programming error, returned as is (-> 500).
func Struct(s any) error {
	err := v.Struct(s)
	var ve validator.ValidationErrors
	if !errors.As(err, &ve) {
		return err
	}
	msgs := make([]string, len(ve))
	fields := make([]response.FieldError, len(ve))
	for i, fe := range ve {
		fields[i] = response.FieldError{Field: fe.Field(), Rule: fe.Tag(), Param: fe.Param()}
		msgs[i] = fe.Field() + ": " + fe.Tag()
		if fe.Param() != "" {
			msgs[i] += "=" + fe.Param()
		}
	}
	e := response.BadRequest(strings.Join(msgs, "; "))
	e.Fields = fields
	return e
}
