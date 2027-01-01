package orders

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// billResequencingOn reads the brand's own switch (set only by a CRM administrator, see
// internal/auth.BillResequencingOn). It is checked again here, on every route, even though the
// permission that guards these routes is already stripped when the switch is off: a token issued
// in the last few seconds (the permission cache) must never be enough to reach a disabled feature.
func billResequencingOn(ctx context.Context, d dbq, brandID string) bool {
	var on bool
	_ = d.QueryRow(ctx, `SELECT bill_resequencing_enabled FROM core.brands WHERE id=$1::bigint`, brandID).Scan(&on)
	return on
}

func (h *Handler) requireBillResequencing(w http.ResponseWriter, r *http.Request) bool {
	if !billResequencingOn(r.Context(), h.DB, claims(r).BrandID) {
		httpx.Error(w, http.StatusForbidden, "bill resequencing is not enabled for your restaurant. Ask your CRM contact to turn it on")
		return false
	}
	return true
}

// ======================= delete a bill =======================

// deleteBillTx hard-deletes one bill inside an already-open transaction: the row itself is removed
// from pos.bills, which cascades to its payments and any loyalty.ledger entries earned or redeemed
// against it (see migration 000016); nothing of it is left in the database, only the audit_logs
// entry recorded below. Its number can then be reclaimed by running resequencing. Eligible: a bill
// of a billed or paid order (not open, not void). Shared by DeleteBill (one bill) and
// DeleteBillsBulk (many) so both check eligibility the same way and leave the same audit trail. A
// validation failure comes back as a *UserError (see asUserError) the caller can show as-is; any
// other error is a real DB problem.
func deleteBillTx(ctx context.Context, tx pgx.Tx, outlet, brandID, userID, id, reason string) (orderID string, err error) {
	var status, invoiceNo string
	err = tx.QueryRow(ctx, `
		SELECT order_id::text, status, invoice_no
		FROM pos.bills WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, id, outlet).
		Scan(&orderID, &status, &invoiceNo)
	if err == pgx.ErrNoRows {
		return "", userErr(http.StatusNotFound, "bill not found")
	} else if err != nil {
		return "", err
	}
	if status == "void" {
		return "", userErr(http.StatusConflict, "a void bill cannot be deleted")
	}
	var ostatus string
	err = tx.QueryRow(ctx, `SELECT status FROM pos.orders WHERE id=$1::bigint AND outlet_id=$2::bigint FOR UPDATE`, orderID, outlet).Scan(&ostatus)
	if err == pgx.ErrNoRows {
		return "", userErr(http.StatusNotFound, "order not found")
	} else if err != nil {
		return "", err
	}
	if ostatus != "billed" && ostatus != "paid" {
		return "", userErr(http.StatusConflict, "only a billed or paid order's bill can be deleted")
	}

	// recorded before the row disappears, so the audit trail keeps the invoice number the bill had
	audit(ctx, tx, brandID, outlet, userID, "bill.delete", "bill", id,
		map[string]any{"reason": reason, "order_id": orderID, "invoice_no": invoiceNo, "order_status": ostatus})
	if _, err := tx.Exec(ctx, `DELETE FROM pos.bills WHERE id=$1::bigint`, id); err != nil {
		return "", err
	}
	return orderID, nil
}

// DeleteBill hard-deletes one bill. Needs bill.delete, which only exists while the restaurant's
// Bill Resequencing switch is on.
func (h *Handler) DeleteBill(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	reason, ok := reasonOf(w, r)
	if !ok {
		return
	}
	c := claims(r)
	outlet := outletOf(r)
	if !h.requireBillResequencing(w, r) {
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	orderID, err := deleteBillTx(r.Context(), tx, outlet, c.BrandID, c.Subject, id, reason)
	if err != nil {
		h.fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outlet, nil, "bill.deleted", map[string]any{"bill_id": id, "order_id": orderID})
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "deleted": true})
}

// DeleteBillsBulk hard-deletes many bills at once, one reason for all of them. Each bill gets its
// own transaction, so one ineligible bill in the batch does not block the rest; the response lists
// exactly what happened to each id. Needs bill.delete, same as DeleteBill.
func (h *Handler) DeleteBillsBulk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []string `json:"ids"`
		Reason string   `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) < 3 || len(in.Reason) > 200 {
		httpx.Error(w, http.StatusBadRequest, "write a short reason (3 to 200 characters)")
		return
	}
	if len(in.IDs) == 0 {
		httpx.Error(w, http.StatusBadRequest, "choose at least one bill")
		return
	}
	if len(in.IDs) > 200 {
		httpx.Error(w, http.StatusBadRequest, "too many bills at once (up to 200)")
		return
	}
	for _, id := range in.IDs {
		if !httpx.IsID(id) {
			httpx.Error(w, http.StatusBadRequest, "invalid bill id")
			return
		}
	}
	c := claims(r)
	outlet := outletOf(r)
	if !h.requireBillResequencing(w, r) {
		return
	}

	type result struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
		Error   string `json:"error,omitempty"`
	}
	results := make([]result, 0, len(in.IDs))
	deleted := 0
	for _, id := range in.IDs {
		orderID, err := func() (string, error) {
			tx, err := h.DB.Begin(r.Context())
			if err != nil {
				return "", err
			}
			defer tx.Rollback(r.Context())
			orderID, err := deleteBillTx(r.Context(), tx, outlet, c.BrandID, c.Subject, id, in.Reason)
			if err != nil {
				return "", err
			}
			return orderID, tx.Commit(r.Context())
		}()
		if err != nil {
			msg := "could not delete this bill"
			if ue, ok := asUserError(err); ok {
				msg = ue.Msg
			}
			results = append(results, result{ID: id, Deleted: false, Error: msg})
			continue
		}
		deleted++
		results = append(results, result{ID: id, Deleted: true})
		h.N.Event(outlet, nil, "bill.deleted", map[string]any{"bill_id": id, "order_id": orderID})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"deleted": deleted, "count": len(in.IDs), "results": results})
}

// ======================= resequencing (backfill) =======================

type seqBillRow struct {
	ID         string
	InvoiceNo  string
	OldSeqNo   *int
	GrandTotal int64
	CreatedAt  time.Time
}

// seqPlan is one line of a resequencing plan: what a bill's internal number is now, and what it
// would become. NewSeqNo always starts at 1 and has no gaps; InvoiceNo is shown only so staff can
// tell bills apart, and is never itself changed.
type seqPlan struct {
	BillID     string    `json:"bill_id"`
	InvoiceNo  string    `json:"invoice_no"`
	GrandTotal int64     `json:"grand_total"`
	CreatedAt  time.Time `json:"created_at"`
	OldSeqNo   *int      `json:"old_seq_no"`
	NewSeqNo   int       `json:"new_seq_no"`
	Changed    bool      `json:"changed"`
}

// planResequence assigns 1..N, in the order the bills are given (oldest eligible bill first), to
// every LIVE bill of one outlet. It is pure and deterministic: given the same input it always
// produces the same plan, so running it twice with nothing deleted in between changes nothing
// (every Changed is false), and it never produces a duplicate or a gap.
func planResequence(bills []seqBillRow) []seqPlan {
	out := make([]seqPlan, len(bills))
	for i, b := range bills {
		newNo := i + 1
		out[i] = seqPlan{
			BillID: b.ID, InvoiceNo: b.InvoiceNo, GrandTotal: b.GrandTotal, CreatedAt: b.CreatedAt,
			OldSeqNo: b.OldSeqNo, NewSeqNo: newNo, Changed: b.OldSeqNo == nil || *b.OldSeqNo != newNo,
		}
	}
	return out
}

// liveBills reads every live (not deleted, not void) bill of the outlet, in their current order:
// by today's operational number when they have one, else by when they were made.
func liveBills(ctx context.Context, d dbq, outlet string) ([]seqBillRow, error) {
	rows, err := d.Query(ctx, `
		SELECT id::text, invoice_no, bill_seq_no, grand_total, created_at FROM pos.bills
		WHERE outlet_id=$1::bigint AND deleted_at IS NULL AND status <> 'void'
		ORDER BY COALESCE(bill_seq_no, 2147483647), created_at, id`, outlet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []seqBillRow{}
	for rows.Next() {
		var b seqBillRow
		if err := rows.Scan(&b.ID, &b.InvoiceNo, &b.OldSeqNo, &b.GrandTotal, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ResequencePreview shows what Run would do, without changing anything. Needs bill.resequence.
func (h *Handler) ResequencePreview(w http.ResponseWriter, r *http.Request) {
	if !h.requireBillResequencing(w, r) {
		return
	}
	bills, err := liveBills(r.Context(), h.DB, outletOf(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, planResequence(bills))
}

// ResequenceRun renumbers every live bill of the outlet so the internal sequence has no gaps again,
// then records the run. It is safe to call repeatedly: nothing changes once the numbers already
// match the plan (idempotent), and pg_advisory_xact_lock makes two runs of the SAME outlet, or a
// run racing a delete, wait for each other instead of interleaving.
func (h *Handler) ResequenceRun(w http.ResponseWriter, r *http.Request) {
	c := claims(r)
	outlet := outletOf(r)
	if !h.requireBillResequencing(w, r) {
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext('bill_seq:'||$1::text))`, outlet); err != nil {
		httpx.Fail(w, err)
		return
	}
	bills, err := liveBills(r.Context(), tx, outlet)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	plan := planResequence(bills)

	// phase 1: move every bill to a temporary, guaranteed-unique negative number first, so phase 2
	// can freely assign 1..N without ever colliding with a number that has not moved yet
	ids := make([]string, len(plan))
	for i, p := range plan {
		ids[i] = p.BillID
	}
	if len(ids) > 0 {
		if _, err := tx.Exec(r.Context(), `UPDATE pos.bills SET bill_seq_no = -id WHERE id = ANY($1::bigint[])`, ids); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	renumbered := 0
	for _, p := range plan {
		if _, err := tx.Exec(r.Context(), `UPDATE pos.bills SET bill_seq_no=$2 WHERE id=$1::bigint`, p.BillID, p.NewSeqNo); err != nil {
			httpx.Fail(w, err)
			return
		}
		if p.Changed {
			renumbered++
		}
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO pos.bill_resequence_runs (outlet_id, run_by, bills_count, renumbered) VALUES ($1::bigint,$2::bigint,$3,$4)`,
		outlet, c.Subject, len(plan), renumbered); err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), tx, c.BrandID, outlet, c.Subject, "bill.resequence_run", "outlet", outlet,
		map[string]any{"bills_count": len(plan), "renumbered": renumbered})
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outlet, nil, "bills.resequenced", map[string]any{"bills_count": len(plan), "renumbered": renumbered})
	httpx.JSON(w, http.StatusOK, map[string]any{"bills_count": len(plan), "renumbered": renumbered, "bills": plan})
}
