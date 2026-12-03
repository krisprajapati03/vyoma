// Package loyalty is the customer list and the points programme.
//
// Customers belong to the BRAND (found by mobile number). A customer is attached to an order by the cashier;
// when the bill is paid the customer earns points, and points can be redeemed as a discount on the next bill.
// Every point that moves is written to loyalty.ledger (never edited), so the balance can always be explained.
package loyalty

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ DB *pgxpool.Pool }

func New(db *pgxpool.Pool) *Handler { return &Handler{DB: db} }

// dbq is satisfied by the pool and by a transaction.
type dbq interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// ErrNotEnough means the customer has fewer points than the bill wants to redeem.
var ErrNotEnough = errors.New("the customer does not have enough points")

// Settings are the brand's rules. Money is paise.
type Settings struct {
	Enabled     bool `json:"enabled"`
	EarnPer100  int  `json:"earn_per_100"`  // points earned for every 100 rupees paid
	PointValue  int  `json:"point_value"`   // paise of discount one point is worth
	MinRedeem   int  `json:"min_redeem"`    // fewest points that can be redeemed at once
	MaxRedeemBP int  `json:"max_redeem_bp"` // most of a bill (basis points) points may pay for
}

func LoadSettings(ctx context.Context, d dbq, brandID string) (Settings, error) {
	var s Settings
	err := d.QueryRow(ctx, `SELECT loyalty_enabled, loyalty_earn_per_100, loyalty_point_value, loyalty_min_redeem, loyalty_max_redeem_bp
		FROM core.brands WHERE id=$1::bigint`, brandID).Scan(&s.Enabled, &s.EarnPer100, &s.PointValue, &s.MinRedeem, &s.MaxRedeemBP)
	return s, err
}

// NormalizePhone turns "+91 98765-43210", "098765 43210" ... into the 10 digit number. ok is false when it is not
// a valid Indian mobile number.
func NormalizePhone(s string) (string, bool) {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	d := b.String()
	if len(d) == 12 && strings.HasPrefix(d, "91") {
		d = d[2:]
	} else if len(d) == 11 && strings.HasPrefix(d, "0") {
		d = d[1:]
	}
	if len(d) != 10 || d[0] < '6' {
		return "", false
	}
	return d, true
}

// PointsFor is how many points a paid amount earns (rounded down).
func PointsFor(paise int64, earnPer100 int) int64 { return paise * int64(earnPer100) / 10000 }

// ======================= redeeming (called by the billing code) =======================

// Quote checks a redeem request against the rules and returns the discount in paise.
// base is the bill value (paise) after the normal discount; points may pay for at most MaxRedeemBP of it.
func Quote(ctx context.Context, d dbq, brandID, customerID string, points int64, base int64) (int64, error) {
	if points == 0 {
		return 0, nil
	}
	s, err := LoadSettings(ctx, d, brandID)
	if err != nil {
		return 0, err
	}
	switch {
	case !s.Enabled:
		return 0, userError("loyalty points are not switched on for this restaurant")
	case customerID == "":
		return 0, userError("add the customer first, then redeem points")
	case points < 0:
		return 0, userError("points must be a positive number")
	case points < int64(s.MinRedeem):
		return 0, userError("the least you can redeem is %d points", s.MinRedeem)
	}
	var have int64
	if err := d.QueryRow(ctx, `SELECT points FROM loyalty.customers WHERE id=$1::bigint AND brand_id=$2::bigint`, customerID, brandID).Scan(&have); err != nil {
		return 0, err
	}
	if points > have {
		return 0, userError("the customer has only %d points", have)
	}
	amount := points * int64(s.PointValue)
	most := base * int64(s.MaxRedeemBP) / 10000
	if amount > most {
		return 0, userError("points can pay for at most %d%% of the bill: that is %d points", s.MaxRedeemBP/100, most/int64(s.PointValue))
	}
	return amount, nil
}

// Redeem takes the points off the customer INSIDE the payment transaction.
func Redeem(ctx context.Context, d dbq, billID, customerID string, points int64, by string) error {
	if points <= 0 {
		return nil
	}
	var left int64
	err := d.QueryRow(ctx, `UPDATE loyalty.customers SET points = points - $2 WHERE id=$1::bigint AND points >= $2 RETURNING points`, customerID, points).Scan(&left)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotEnough
	}
	if err != nil {
		return err
	}
	_, err = d.Exec(ctx, `INSERT INTO loyalty.ledger (customer_id, bill_id, kind, points, balance_after, created_by)
		VALUES ($1::bigint, $2::bigint, 'redeem', $3, $4, NULLIF($5,'')::bigint)`, customerID, billID, -points, left, by)
	return err
}

// EarnAfterPaid is a hooks.AfterPaid function: a paid bill gives its customer points and counts the visit.
// It runs in a savepoint, so a problem here can never stop a payment.
func EarnAfterPaid(ctx context.Context, tx pgx.Tx, orderID string) error {
	var customerID, billID, brandID string
	var total int64
	err := tx.QueryRow(ctx, `
		SELECT o.customer_id::text, b.id::text, ou.brand_id::text, b.grand_total
		FROM pos.orders o JOIN pos.bills b ON b.order_id=o.id AND b.status='paid' JOIN core.outlets ou ON ou.id=o.outlet_id
		WHERE o.id=$1::bigint AND o.customer_id IS NOT NULL
		ORDER BY b.paid_at DESC LIMIT 1`, orderID).Scan(&customerID, &billID, &brandID, &total)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	s, err := LoadSettings(ctx, tx, brandID)
	if err != nil {
		return err
	}
	earned := int64(0)
	if s.Enabled {
		earned = PointsFor(total, s.EarnPer100)
	}
	var balance int64
	if err := tx.QueryRow(ctx, `
		UPDATE loyalty.customers SET points = points + $2, visits = visits + 1, total_spent = total_spent + $3, last_visit_at = now()
		WHERE id=$1::bigint RETURNING points`, customerID, earned, total).Scan(&balance); err != nil {
		return err
	}
	if earned > 0 {
		_, err = tx.Exec(ctx, `INSERT INTO loyalty.ledger (customer_id, bill_id, kind, points, balance_after)
			VALUES ($1::bigint, $2::bigint, 'earn', $3, $4) ON CONFLICT DO NOTHING`, customerID, billID, earned, balance)
	}
	return err
}

// ======================= errors the caller can show =======================

type UserError struct {
	Status int
	Msg    string
}

func (e *UserError) Error() string { return e.Msg }

func userError(format string, a ...any) error {
	return &UserError{Status: http.StatusBadRequest, Msg: fmt.Sprintf(format, a...)}
}

// AsUserError lets other packages show a loyalty rule message as a clean 4xx.
func AsUserError(err error) (*UserError, bool) {
	var ue *UserError
	if errors.As(err, &ue) {
		return ue, true
	}
	return nil, false
}

func (h *Handler) fail(w http.ResponseWriter, err error) {
	if ue, ok := AsUserError(err); ok {
		httpx.Error(w, ue.Status, ue.Msg)
		return
	}
	httpx.Fail(w, err)
}

func brandOf(r *http.Request) string { return auth.FromContext(r.Context()).BrandID }
