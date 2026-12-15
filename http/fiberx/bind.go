package fiberx

import (
	"github.com/gofiber/fiber/v2"

	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/core/validate"
)

// Bind parses the request body into v and checks its `validate` tags
// (github.com/go-playground/validator). Any failure is a 400 envelope.
//
//	type createUserReq struct {
//	    Email string `json:"email" validate:"required,email"`
//	}
//	var req createUserReq
//	if err := fiberx.Bind(c, &req); err != nil {
//	    return err
//	}
//
// For structs filled from c.ParamsParser or c.QueryParser use validate.Struct.
func Bind(c *fiber.Ctx, v any) error {
	if err := c.BodyParser(v); err != nil {
		return response.BadRequest("invalid request body")
	}
	return validate.Struct(v)
}
