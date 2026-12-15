package gormx

import (
	"errors"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

const (
	spanKey = "nauron:span"
	opKey   = "nauron:op"
)

// tracing is a GORM plugin that wraps every statement in a client span. The query text
// keeps its placeholders ($1): values never reach the span.
type tracing struct{}

func (tracing) Name() string { return "nauron:tracing" }

func (tracing) Initialize(db *gorm.DB) error {
	cb := db.Callback()
	return errors.Join(
		cb.Create().Before("gorm:create").Register("nauron:before_create", before("INSERT")),
		cb.Create().After("gorm:create").Register("nauron:after_create", after),
		cb.Query().Before("gorm:query").Register("nauron:before_query", before("SELECT")),
		cb.Query().After("gorm:query").Register("nauron:after_query", after),
		cb.Update().Before("gorm:update").Register("nauron:before_update", before("UPDATE")),
		cb.Update().After("gorm:update").Register("nauron:after_update", after),
		cb.Delete().Before("gorm:delete").Register("nauron:before_delete", before("DELETE")),
		cb.Delete().After("gorm:delete").Register("nauron:after_delete", after),
		// raw SQL: the operation is read from the statement in after
		cb.Row().Before("gorm:row").Register("nauron:before_row", before("")),
		cb.Row().After("gorm:row").Register("nauron:after_row", after),
		cb.Raw().Before("gorm:raw").Register("nauron:before_raw", before("")),
		cb.Raw().After("gorm:raw").Register("nauron:after_raw", after),
	)
}

func before(op string) func(*gorm.DB) {
	return func(db *gorm.DB) {
		ctx, span := otel.Tracer("github.com/naufalatha/nauron/database/gormx").Start(db.Statement.Context, "db",
			trace.WithSpanKind(trace.SpanKindClient))
		db.Statement.Context = ctx
		db.InstanceSet(spanKey, span)
		db.InstanceSet(opKey, op)
	}
}

func after(db *gorm.DB) {
	v, _ := db.InstanceGet(spanKey)
	span, ok := v.(trace.Span)
	if !ok {
		return
	}
	defer span.End()
	query := db.Statement.SQL.String()
	o, _ := db.InstanceGet(opKey)
	op, _ := o.(string)
	if op == "" {
		if f := strings.Fields(query); len(f) > 0 { // first word, whatever whitespace follows
			op = strings.ToUpper(f[0])
		}
	}
	name := op
	if t := db.Statement.Table; t != "" {
		name += " " + t
	}
	span.SetName(name)
	span.SetAttributes(
		attribute.String("db.system.name", "postgresql"),
		attribute.String("db.operation.name", op),
		attribute.String("db.collection.name", db.Statement.Table),
		attribute.String("db.query.text", query),
	)
	if err := db.Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		span.RecordError(safeErr(err))
		span.SetStatus(codes.Error, "")
	}
}
