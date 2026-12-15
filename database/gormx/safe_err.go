package gormx

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// safeErr is err as telemetry may show it. Postgres messages and details can quote the input
// (`invalid input syntax for type uuid: "..."`), so a *pgconn.PgError keeps only its SQLSTATE
// and the schema names it points at. Callers still get the original error.
func safeErr(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	msg := "postgres error SQLSTATE " + pe.Code
	for _, kv := range [][2]string{{"table", pe.TableName}, {"column", pe.ColumnName}, {"constraint", pe.ConstraintName}} {
		if kv[1] != "" {
			msg += fmt.Sprintf(" %s=%s", kv[0], kv[1])
		}
	}
	return errors.New(msg)
}
