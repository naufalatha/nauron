package fiberx

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gofiber/fiber/v2"

	"github.com/naufalatha/nauron/core/header"
	"github.com/naufalatha/nauron/core/response"
	"github.com/naufalatha/nauron/internal/httpcore"
)

// OK writes 200 with data.
func OK(c *fiber.Ctx, data any) error { return write(c, http.StatusOK, data, nil) }

// Created writes 201 with data.
func Created(c *fiber.Ctx, data any) error { return write(c, http.StatusCreated, data, nil) }

// List writes 200 with data and pagination meta.
func List(c *fiber.Ctx, data any, meta response.Meta) error {
	return write(c, http.StatusOK, data, &meta)
}

func write(c *fiber.Ctx, status int, data any, meta *response.Meta) error {
	return c.Status(status).JSON(httpcore.OKBody(data, meta, c.GetRespHeader(header.XRequestID)))
}

// Fail writes the error envelope. *response.Error keeps its status/code, fiber errors (404
// route, 405, bad body) keep their status, anything else becomes a 500 with a generic message
// so internals never leak to clients. A 5xx is logged (slog.Default) and recorded on the
// request span. Handlers usually just return the error instead: New's error handler does this.
func Fail(c *fiber.Ctx, err error) error { return fail(c, slog.Default(), err) }

func fail(c *fiber.Ctx, log *slog.Logger, err error) error {
	e := httpcore.Failure(c.UserContext(), log, fromFiber(err), c.Path())
	return c.Status(e.Status).JSON(httpcore.ErrorBody(e, c.GetRespHeader(header.XRequestID)))
}

// fromFiber turns a *fiber.Error into a *response.Error; other errors pass through.
func fromFiber(err error) error {
	var re *response.Error
	var fe *fiber.Error
	if !errors.As(err, &re) && errors.As(err, &fe) {
		return response.NewError(fe.Code, httpcore.CodeFor(fe.Code), fe.Message)
	}
	return err
}
