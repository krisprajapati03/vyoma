// Package hooks lets modules react to core events without importing each other.
package hooks

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// TxHook runs INSIDE the database transaction of the event; returning an error rolls the event back.
type TxHook func(ctx context.Context, tx pgx.Tx, orderID string) error

// AfterPaid runs when a bill becomes fully paid (inventory registers stock deduction here).
var AfterPaid []TxHook
