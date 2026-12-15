package fiberx

import (
	"mime"

	"github.com/gofiber/fiber/v3"

	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/core/validate"
)

// Bind parses the JSON body into v and checks its `validate` tags
// (github.com/go-playground/validator). A body that is not JSON, missing or malformed is a
// 400 "invalid request body", like httpx and ginx.
//
//	type createUserReq struct {
//	    Email string `json:"email" validate:"required,email"`
//	}
//	var req createUserReq
//	if err := fiberx.Bind(c, &req); err != nil {
//	    return err
//	}
//
// For structs filled from c.Bind().URI or c.Bind().Query use validate.Struct.
func Bind(c fiber.Ctx, v any) error {
	if ct, _, _ := mime.ParseMediaType(c.Get(fiber.HeaderContentType)); ct != fiber.MIMEApplicationJSON {
		return response.BadRequest("invalid request body")
	}
	if err := c.Bind().JSON(v); err != nil {
		return response.BadRequest("invalid request body")
	}
	return validate.Struct(v)
}
