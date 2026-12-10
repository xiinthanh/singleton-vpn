package api

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// SQLSTATE codes the handlers react to.
const (
	codeUniqueViolation    = "23505"
	codeExclusionViolation = "23P01" // e.g. overlapping node ranges
)

// pgViolation reports the SQLSTATE code and constraint name if err came from
// Postgres rejecting a row, or ("", "") otherwise.
func pgViolation(err error) (code, constraint string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code, pgErr.ConstraintName
	}
	return "", ""
}
