package orders

import (
	"context"

	"github.com/crew/online-pos/backend/internal/billing"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Small exported helpers for the QR module (it lives in its own package).

func LoadOrder(ctx context.Context, db *pgxpool.Pool, outletID, orderID string) (*OrderView, error) {
	return loadOrder(ctx, db, outletID, orderID)
}

func BillFor(ctx context.Context, db *pgxpool.Pool, outletID, billID string) (*BillDetail, error) {
	return billDetail(ctx, db, outletID, billID)
}

// Estimate prices the running order with the outlet's tax settings (no discount): the guest sees a live total.
func Estimate(ctx context.Context, db *pgxpool.Pool, orderID string) (*billing.Result, error) {
	var ts taxSettings
	if err := db.QueryRow(ctx, `
		SELECT ou.tax_mode, ou.price_mode, ou.gst_rate_bp, ou.service_charge_bp
		FROM pos.orders o JOIN core.outlets ou ON ou.id=o.outlet_id WHERE o.id=$1::bigint`, orderID).Scan(&ts.TaxMode, &ts.PriceMode, &ts.RateBP, &ts.ServiceBP); err != nil {
		return nil, err
	}
	res, err := calcOrder(ctx, db, orderID, ts, "", 0, 0)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// UserErr lets other packages return errors with an HTTP status.
func UserErr(status int, msg string) error { return &UserError{Status: status, Msg: msg} }

// AsUserError is the matching check.
func AsUserError(err error) (*UserError, bool) { return asUserError(err) }
