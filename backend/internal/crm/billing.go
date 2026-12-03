package crm

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

const gstBP = 1800 // 18% GST on the SaaS fee

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// nextInvoiceNo gives CRM/25-26/0001 style numbers, one counter per financial year.
func nextInvoiceNo(r *http.Request, q querier) (string, error) {
	fy := financialYear(time.Now())
	var n int
	err := q.QueryRow(r.Context(), `
		INSERT INTO crm.invoice_seq (fy, last) VALUES ($1, 1)
		ON CONFLICT (fy) DO UPDATE SET last = invoice_seq.last + 1 RETURNING last`, fy).Scan(&n)
	if err != nil {
		return "", err
	}
	s := itoa(n)
	for len(s) < 4 {
		s = "0" + s
	}
	return "CRM/" + fy + "/" + s, nil
}

// createInvoice writes the invoice with two separate lines: the SaaS fee and GST at 18%.
// subID may be empty (one-off invoice). applied=true means the paid period is already on the subscription.
func createInvoice(r *http.Request, q querier, actor, brandID, subID, desc string, subtotal int64, applied bool) (string, string, error) {
	return createInvoiceLines(r, q, actor, brandID, subID, desc, []feeLine{{desc, subtotal}}, applied)
}

// feeLine is one charge on an invoice (GST is added once on the total).
type feeLine struct {
	Desc   string
	Amount int64
}

// subscriptionLines builds the charges for one billing cycle of a subscription: the plan fee, plus one line
// for the extra users the restaurant bought. extraEach is the price of one extra user for this cycle.
func subscriptionLines(planName, cycle string, planPrice int64, extras int, extraEach int64, what string) []feeLine {
	lines := []feeLine{{planName + " plan, " + cycle + " " + what, planPrice}}
	if extras > 0 && extraEach > 0 {
		lines = append(lines, feeLine{itoa(extras) + " extra user(s) x " + rupees(extraEach), int64(extras) * extraEach})
	}
	return lines
}

func sumLines(lines []feeLine) int64 {
	var t int64
	for _, l := range lines {
		t += l.Amount
	}
	return t
}

func joinDesc(lines []feeLine) string {
	d := make([]string, len(lines))
	for i, l := range lines {
		d[i] = l.Desc
	}
	return strings.Join(d, " + ")
}

func createInvoiceLines(r *http.Request, q querier, actor, brandID, subID, desc string, lines []feeLine, applied bool) (string, string, error) {
	no, err := nextInvoiceNo(r, q)
	if err != nil {
		return "", "", err
	}
	subtotal := sumLines(lines)
	tax := gstOf(subtotal, gstBP)
	var sub any
	if subID != "" {
		sub = subID
	}
	var id string
	err = q.QueryRow(r.Context(), `
		INSERT INTO crm.invoices (invoice_no, brand_id, subscription_id, description, subtotal, tax_bp, tax_amount, total, period_applied, created_by)
		VALUES ($1,$2::bigint,$3::bigint,$4,$5,$6,$7,$8,$9,$10::bigint) RETURNING id::text`,
		no, brandID, sub, desc, subtotal, gstBP, tax, subtotal+tax, applied, actor).Scan(&id)
	if err != nil {
		return "", "", err
	}
	for i, l := range lines {
		if _, err = q.Exec(r.Context(), `INSERT INTO crm.invoice_lines (invoice_id, position, description, kind, amount) VALUES ($1::bigint,$2,$3,'fee',$4)`,
			id, i+1, l.Desc, l.Amount); err != nil {
			return "", "", err
		}
	}
	if _, err = q.Exec(r.Context(), `INSERT INTO crm.invoice_lines (invoice_id, position, description, kind, amount) VALUES ($1::bigint,$2,'GST @ 18%','tax',$3)`,
		id, len(lines)+1, tax); err != nil {
		return "", "", err
	}
	if err = audit(r.Context(), q, actor, "invoice.create", "invoice", id, map[string]any{"invoice_no": no, "brand_id": brandID, "total": subtotal + tax}); err != nil {
		return "", "", err
	}
	return id, no, nil
}

// applyPeriod adds one billing cycle to the subscription and makes it active. An active subscription that
// has not run out yet is extended from its end date, otherwise from today. Moves the linked lead to "paid".
func applyPeriod(r *http.Request, q querier, s subState) (time.Time, error) {
	base := time.Now()
	if s.Status == "active" && s.EndsAt.After(base) {
		base = s.EndsAt
	}
	ends := addCycle(base, s.Cycle)
	_, err := q.Exec(r.Context(), `
		UPDATE crm.subscriptions SET status='active', ends_at=$2, starts_at = CASE WHEN status='active' THEN starts_at ELSE now() END
		WHERE id=$1::bigint`, s.ID, ends)
	if err != nil {
		return ends, err
	}
	leadForward(r, q, s.BrandID, "paid")
	return ends, nil
}

// ---------------- invoices ----------------

type invoiceRow struct {
	ID          string    `json:"id"`
	InvoiceNo   string    `json:"invoice_no"`
	BrandID     string    `json:"brand_id"`
	Brand       string    `json:"brand"`
	Description string    `json:"description"`
	Subtotal    int64     `json:"subtotal"`
	TaxAmount   int64     `json:"tax_amount"`
	Total       int64     `json:"total"`
	Paid        int64     `json:"paid"`
	Status      string    `json:"status"`
	IssuedOn    string    `json:"issued_on"`
	DueOn       string    `json:"due_on"`
	Overdue     bool      `json:"overdue"`
	CreatedAt   time.Time `json:"created_at"`
}

const invoiceSelect = `
	SELECT i.id::text, i.invoice_no, i.brand_id::text, b.name, i.description, i.subtotal, i.tax_amount, i.total,
	       COALESCE((SELECT SUM(amount) FROM crm.payments p WHERE p.invoice_id=i.id),0)::bigint, i.status,
	       to_char(i.issued_on,'YYYY-MM-DD'), to_char(i.due_on,'YYYY-MM-DD'),
	       (i.status='unpaid' AND i.due_on < (now() AT TIME ZONE 'Asia/Kolkata')::date), i.created_at
	FROM crm.invoices i JOIN core.brands b ON b.id=i.brand_id`

func scanInvoice(row rowScanner) (invoiceRow, error) {
	var i invoiceRow
	err := row.Scan(&i.ID, &i.InvoiceNo, &i.BrandID, &i.Brand, &i.Description, &i.Subtotal, &i.TaxAmount, &i.Total, &i.Paid,
		&i.Status, &i.IssuedOn, &i.DueOn, &i.Overdue, &i.CreatedAt)
	return i, err
}

func (h *Handler) ListInvoices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status, brand, search := q.Get("status"), q.Get("brand_id"), clean(q.Get("q"))
	if brand != "" && !httpx.IsID(brand) {
		bad(w, "invalid brand")
		return
	}
	if status != "" && !oneOf(status, "unpaid", "paid", "void", "overdue") {
		bad(w, "unknown status")
		return
	}
	limit, offset := pageParams(r, 200, 500)
	rows, err := h.DB.Query(r.Context(), invoiceSelect+`
		WHERE ($1='' OR i.status=$1 OR ($1='overdue' AND i.status='unpaid' AND i.due_on < (now() AT TIME ZONE 'Asia/Kolkata')::date))
		  AND ($2='' OR i.brand_id::text=$2)
		  AND ($3='' OR i.invoice_no ILIKE $3 OR b.name ILIKE $3)
		ORDER BY i.created_at DESC LIMIT $4 OFFSET $5`, status, brand, likeOrEmpty(search), limit, offset)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []invoiceRow{}
	for rows.Next() {
		i, err := scanInvoice(rows)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, i)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) GetInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	inv, err := scanInvoice(h.DB.QueryRow(ctx, invoiceSelect+` WHERE i.id=$1::bigint`, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var legal, email, phone string
	var subID *string
	var plan string
	var paidAt *time.Time
	_ = h.DB.QueryRow(ctx, `
		SELECT COALESCE(b.legal_name,''), COALESCE(b.email,''), COALESCE(b.phone,''), i.subscription_id::text,
		       COALESCE((SELECT p.name FROM crm.subscriptions s JOIN crm.plans p ON p.id=s.plan_id WHERE s.id=i.subscription_id),''), i.paid_at
		FROM crm.invoices i JOIN core.brands b ON b.id=i.brand_id WHERE i.id=$1::bigint`, id).Scan(&legal, &email, &phone, &subID, &plan, &paidAt)
	var gstin, address string
	_ = h.DB.QueryRow(ctx, `SELECT COALESCE(gstin,''), COALESCE(NULLIF(address,'')||', ','')||COALESCE(city,'') FROM core.outlets WHERE brand_id=$1::bigint ORDER BY created_at LIMIT 1`, inv.BrandID).Scan(&gstin, &address)

	type line struct {
		Description string `json:"description"`
		Kind        string `json:"kind"`
		Amount      int64  `json:"amount"`
	}
	lines := []line{}
	rows, err := h.DB.Query(ctx, `SELECT description, kind, amount FROM crm.invoice_lines WHERE invoice_id=$1::bigint ORDER BY position`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.Description, &l.Kind, &l.Amount); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		lines = append(lines, l)
	}
	rows.Close()

	type payment struct {
		ID         string    `json:"id"`
		Amount     int64     `json:"amount"`
		Method     string    `json:"method"`
		Reference  string    `json:"reference"`
		PaidOn     string    `json:"paid_on"`
		ReceivedBy string    `json:"received_by"`
		CreatedAt  time.Time `json:"created_at"`
	}
	pays := []payment{}
	rows, err = h.DB.Query(ctx, `
		SELECT p.id::text, p.amount, p.method, p.reference, to_char(p.paid_on,'YYYY-MM-DD'), COALESCE(u.name,''), p.created_at
		FROM crm.payments p LEFT JOIN crm.users u ON u.id=p.received_by WHERE p.invoice_id=$1::bigint ORDER BY p.created_at`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var p payment
		if err := rows.Scan(&p.ID, &p.Amount, &p.Method, &p.Reference, &p.PaidOn, &p.ReceivedBy, &p.CreatedAt); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		pays = append(pays, p)
	}
	rows.Close()

	httpx.JSON(w, http.StatusOK, map[string]any{
		"invoice": inv, "lines": lines, "payments": pays, "balance": inv.Total - inv.Paid, "paid_at": paidAt,
		"subscription_id": subID, "plan": plan,
		"bill_to": map[string]string{"name": inv.Brand, "legal_name": legal, "email": email, "phone": phone, "gstin": gstin, "address": address},
		"seller": map[string]string{
			"name":    envOr("CRM_COMPANY_NAME", "POS SaaS Pvt Ltd"),
			"address": envOr("CRM_COMPANY_ADDRESS", ""),
			"gstin":   envOr("CRM_COMPANY_GSTIN", ""),
			"email":   envOr("CRM_COMPANY_EMAIL", ""),
			"upi":     envOr("CRM_COMPANY_UPI", ""),
		},
	})
}

type invoiceIn struct {
	BrandID        string `json:"brand_id"`
	SubscriptionID string `json:"subscription_id"`
	Description    string `json:"description"`
	Amount         int64  `json:"amount"` // paise before GST; empty = plan price of the subscription
}

func (h *Handler) CreateInvoice(w http.ResponseWriter, r *http.Request) {
	var in invoiceIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Description = clean(in.Description)
	if tooLong(in.Description, 200) || in.Amount < 0 || in.Amount > 100000000000 {
		bad(w, "check the description and amount")
		return
	}
	ctx := r.Context()
	brandID := in.BrandID
	desc, amount := in.Description, in.Amount
	applied := true // one-off invoices never touch a subscription
	var subLinesOut []feeLine
	if in.SubscriptionID != "" {
		if !httpx.IsID(in.SubscriptionID) {
			bad(w, "invalid subscription")
			return
		}
		var planName, cycle string
		var price, extraEach int64
		var extras int
		var status string
		err := h.DB.QueryRow(ctx, `
			SELECT s.brand_id::text, p.name, s.billing_cycle, CASE WHEN s.billing_cycle='yearly' THEN p.price_yearly ELSE p.price_monthly END,
			       CASE WHEN s.billing_cycle='yearly' THEN p.extra_user_yearly ELSE p.extra_user_monthly END, s.extra_users, s.status
			FROM crm.subscriptions s JOIN crm.plans p ON p.id=s.plan_id WHERE s.id=$1::bigint`, in.SubscriptionID).Scan(&brandID, &planName, &cycle, &price, &extraEach, &extras, &status)
		if err != nil {
			bad(w, "the subscription does not exist")
			return
		}
		if status == "cancelled" {
			conflict(w, "this subscription is cancelled")
			return
		}
		// the normal invoice covers the plan AND the extra users; a typed description or amount replaces that
		if desc == "" && amount == 0 {
			subLinesOut = subscriptionLines(planName, cycle, price, extras, extraEach, "subscription")
			desc, amount = joinDesc(subLinesOut), sumLines(subLinesOut)
		} else {
			if desc == "" {
				desc = planName + " plan, " + cycle + " subscription"
			}
			if amount == 0 {
				amount = price
			}
		}
		applied = false // paying it adds one billing cycle
	}
	if !httpx.IsID(brandID) {
		bad(w, "choose a restaurant or a subscription")
		return
	}
	if desc == "" {
		bad(w, "write a description for the invoice")
		return
	}
	if amount <= 0 {
		bad(w, "enter an amount greater than zero")
		return
	}
	var exists bool
	if err := h.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.brands WHERE id=$1::bigint)`, brandID).Scan(&exists); err != nil || !exists {
		bad(w, "the restaurant does not exist")
		return
	}
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	lines := subLinesOut
	if lines == nil {
		lines = []feeLine{{desc, amount}}
	}
	id, no, err := createInvoiceLines(r, tx, actorOf(r).ID, brandID, in.SubscriptionID, desc, lines, applied)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id, "invoice_no": no})
}

func (h *Handler) VoidInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var paid int64
	var status string
	_ = h.DB.QueryRow(r.Context(), `SELECT status, COALESCE((SELECT SUM(amount) FROM crm.payments WHERE invoice_id=i.id),0) FROM crm.invoices i WHERE id=$1::bigint`, id).Scan(&status, &paid)
	if status == "" {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	if status != "unpaid" || paid > 0 {
		conflict(w, "only an invoice with no payment can be voided")
		return
	}
	if _, err := h.DB.Exec(r.Context(), `UPDATE crm.invoices SET status='void' WHERE id=$1::bigint`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "invoice.void", "invoice", id, nil)
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "void"})
}

// RecordPayment adds a manual payment (upi, bank, cash or cheque). When the invoice is fully paid it becomes
// "paid" and, if it belongs to a subscription whose period was not applied yet, the subscription is activated.
func (h *Handler) RecordPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Amount    int64  `json:"amount"`
		Method    string `json:"method"`
		Reference string `json:"reference"`
		PaidOn    string `json:"paid_on"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reference = clean(in.Reference)
	if !oneOf(in.Method, "upi", "bank", "cash", "cheque") {
		bad(w, "payment method must be upi, bank, cash or cheque")
		return
	}
	if in.Method != "cash" && in.Reference == "" {
		bad(w, "enter the UPI / bank / cheque reference number")
		return
	}
	if tooLong(in.Reference, 100) || in.Amount < 0 {
		bad(w, "check the reference and amount")
		return
	}
	paidOn := todayIST()
	if in.PaidOn != "" {
		d, err := time.Parse("2006-01-02", in.PaidOn)
		if err != nil || d.After(time.Now().In(ist).AddDate(0, 0, 1)) {
			bad(w, "enter a valid payment date that is not in the future")
			return
		}
		paidOn = in.PaidOn
	}
	ctx := r.Context()
	actor := actorOf(r).ID
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var status, brandID string
	var total int64
	var subID *string
	var applied bool
	err = tx.QueryRow(ctx, `SELECT status, total, brand_id::text, subscription_id::text, period_applied FROM crm.invoices WHERE id=$1::bigint FOR UPDATE`, id).
		Scan(&status, &total, &brandID, &subID, &applied)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if status != "unpaid" {
		conflict(w, "this invoice is "+status+" and cannot take a payment")
		return
	}
	var paid int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(amount),0) FROM crm.payments WHERE invoice_id=$1::bigint`, id).Scan(&paid); err != nil {
		httpx.Fail(w, err)
		return
	}
	balance := total - paid
	if in.Amount == 0 {
		in.Amount = balance
	}
	if in.Amount <= 0 || in.Amount > balance {
		bad(w, "the amount must be between 1 paisa and the balance due")
		return
	}
	var payID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO crm.payments (invoice_id, amount, method, reference, paid_on, received_by)
		VALUES ($1::bigint,$2,$3,$4,$5::date,$6::bigint) RETURNING id::text`, id, in.Amount, in.Method, in.Reference, paidOn, actor).Scan(&payID); err != nil {
		httpx.Fail(w, err)
		return
	}
	fullyPaid := in.Amount == balance
	var newEnd *time.Time
	if fullyPaid {
		if _, err := tx.Exec(ctx, `UPDATE crm.invoices SET status='paid', paid_at=now() WHERE id=$1::bigint`, id); err != nil {
			httpx.Fail(w, err)
			return
		}
		if subID != nil && !applied {
			s, err := lockSub(r, tx, *subID)
			if err != nil {
				httpx.Fail(w, err)
				return
			}
			if s.Status != "cancelled" {
				ends, err := applyPeriod(r, tx, s)
				if err != nil {
					httpx.Fail(w, err)
					return
				}
				newEnd = &ends
				if _, err := tx.Exec(ctx, `UPDATE crm.invoices SET period_applied=true WHERE id=$1::bigint`, id); err != nil {
					httpx.Fail(w, err)
					return
				}
			}
		} else {
			leadForward(r, tx, brandID, "paid")
		}
	}
	if err := audit(ctx, tx, actor, "payment.record", "invoice", id, map[string]any{
		"payment_id": payID, "amount": in.Amount, "method": in.Method, "reference": in.Reference, "fully_paid": fullyPaid, "subscription_ends_at": newEnd}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": payID, "fully_paid": fullyPaid, "subscription_ends_at": newEnd})
}
