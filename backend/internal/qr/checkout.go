package qr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/orders"
	"github.com/crew/online-pos/backend/internal/push"
	"github.com/crew/online-pos/backend/internal/razorpay"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Pay-first QR orders:
//
//	cart -> Quote (prices + tax) -> Checkout (saved, unpaid) -> money confirmed -> fulfil() -> kitchen + manager
//
// The money is confirmed by Razorpay itself (online) or by a cashier (UPI id / counter). The browser only ever says
// "please look", never "it is paid".

func checkCart(items []orders.ItemReq) error {
	if len(items) == 0 || len(items) > 20 {
		return orders.UserErr(400, "choose between 1 and 20 different items")
	}
	for i := range items {
		if items[i].Qty < 1 || items[i].Qty > 10 {
			return orders.UserErr(400, "you can order up to 10 of one item at a time")
		}
		items[i].Note = strings.TrimSpace(items[i].Note)
		if len(items[i].Note) > 120 {
			return orders.UserErr(400, "note is too long")
		}
		if len(items[i].ModifierIDs) > 20 {
			return orders.UserErr(400, "too many add-ons on one item")
		}
	}
	return nil
}

// ======================= the restaurant's Razorpay keys (Admin) =======================

// gateway returns the outlet's Razorpay client, or nil when no keys are set.
func (h *Handler) gateway(ctx context.Context, outletID string) (*razorpay.Client, error) {
	var keyID string
	var sealed []byte
	err := h.DB.QueryRow(ctx, `SELECT key_id, key_secret FROM core.payment_gateways WHERE outlet_id=$1::bigint`, outletID).Scan(&keyID, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	secret, err := h.vault.Open(outletID, sealed)
	if err != nil {
		return nil, fmt.Errorf("the saved Razorpay secret cannot be read, enter the keys again: %w", err)
	}
	return &razorpay.Client{Base: h.rzpURL, KeyID: keyID, Secret: secret}, nil
}

func (h *Handler) GetGateway(w http.ResponseWriter, r *http.Request) {
	g, err := h.gateway(r.Context(), auth.OutletID(r.Context()))
	if err != nil {
		log.Printf("gateway: %v", err)
	}
	resp := map[string]any{"connected": g != nil, "key_id": "", "needs_reentry": err != nil}
	if g != nil {
		resp["key_id"] = g.KeyID // the secret is never sent back
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// waitingOnline refuses a key change while guests are in the middle of paying: their money could no longer be found.
func (h *Handler) waitingOnline(r *http.Request) error {
	var n int
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM qr.checkouts WHERE outlet_id=$1::bigint AND method='online' AND status='pending'`, auth.OutletID(r.Context())).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return orders.UserErr(409, "a guest is paying online right now. Please try again in a few minutes")
	}
	return nil
}

func (h *Handler) SetGateway(w http.ResponseWriter, r *http.Request) {
	var in struct {
		KeyID     string `json:"key_id"`
		KeySecret string `json:"key_secret"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.KeyID, in.KeySecret = strings.TrimSpace(in.KeyID), strings.TrimSpace(in.KeySecret)
	if !strings.HasPrefix(in.KeyID, "rzp_") || len(in.KeyID) > 60 || len(in.KeySecret) < 10 || len(in.KeySecret) > 100 {
		httpx.Error(w, http.StatusBadRequest, "enter the Key ID (it starts with rzp_) and the Key Secret from your Razorpay dashboard")
		return
	}
	if err := h.waitingOnline(r); err != nil {
		h.fail(w, err)
		return
	}
	client := &razorpay.Client{Base: h.rzpURL, KeyID: in.KeyID, Secret: in.KeySecret}
	if err := client.Check(r.Context()); errors.Is(err, razorpay.ErrKeys) {
		httpx.Error(w, http.StatusBadRequest, "Razorpay did not accept these keys. Please copy them again")
		return
	} else if err != nil {
		log.Printf("gateway check: %v", err)
		httpx.Error(w, http.StatusBadGateway, "Razorpay could not be reached to check the keys. Please try again")
		return
	}
	outlet, c := auth.OutletID(r.Context()), auth.FromContext(r.Context())
	sealed, err := h.vault.Seal(outlet, in.KeySecret)
	if err == nil {
		_, err = h.DB.Exec(r.Context(), `
			INSERT INTO core.payment_gateways (outlet_id, key_id, key_secret, updated_by) VALUES ($1::bigint,$2,$3,$4::bigint)
			ON CONFLICT (outlet_id) DO UPDATE SET key_id=$2, key_secret=$3, updated_by=$4::bigint, updated_at=now()`, outlet, in.KeyID, sealed, c.Subject)
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.audit(r.Context(), c.BrandID, outlet, c.Subject, "gateway.set", "outlet", outlet, map[string]any{"key_id": in.KeyID})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteGateway(w http.ResponseWriter, r *http.Request) {
	if err := h.waitingOnline(r); err != nil {
		h.fail(w, err)
		return
	}
	outlet, c := auth.OutletID(r.Context()), auth.FromContext(r.Context())
	if _, err := h.DB.Exec(r.Context(), `DELETE FROM core.payment_gateways WHERE outlet_id=$1::bigint`, outlet); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.audit(r.Context(), c.BrandID, outlet, c.Subject, "gateway.removed", "outlet", outlet, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) audit(ctx context.Context, brandID, outletID, userID, action, entity, id string, meta map[string]any) {
	_, _ = h.DB.Exec(ctx, `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES ($1::bigint,$2::bigint,NULLIF($3,'')::bigint,$4,$5,$6,$7)`, brandID, outletID, userID, action, entity, id, meta)
}

// ======================= guest: price, pay =======================

// methods lists how a guest can pay here. With online payment on, the UPI id (which a cashier must check by hand) is not offered.
func (h *Handler) methods(ctx context.Context, outletID, upiID string) []string {
	g, err := h.gateway(ctx, outletID)
	if err != nil {
		log.Printf("gateway: %v", err)
	}
	switch {
	case g != nil:
		return []string{"online", "counter"}
	case upiID != "":
		return []string{"upi", "counter"}
	}
	return []string{"counter"}
}

// Quote: POST /qr/t/{token}/quote. The cart's real total, tax included, before paying.
func (h *Handler) Quote(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in struct {
		Items []orders.ItemReq `json:"items"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !h.limiter.allow("quote:"+ip(r), 60, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "slow down a little")
		return
	}
	t, err := h.tableByToken(r, chi.URLParam(r, "token"))
	if err == nil && !t.QREnabled {
		err = orders.UserErr(403, "QR ordering is not available at this restaurant")
	}
	if err == nil {
		err = checkCart(in.Items)
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	q, err := orders.QuoteItems(r.Context(), h.DB, t.BrandID, t.OutletID, in.Items)
	if err != nil {
		h.fail(w, err)
		return
	}
	b, err := q.Total()
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"subtotal": b.Subtotal, "service_charge": b.ServiceCharge, "tax": b.CGST + b.SGST, "gst_rate_bp": q.RateBP, "round_off": b.RoundOff,
		"inclusive": q.PriceMode == "inclusive", "total": b.GrandTotal, "methods": h.methods(r.Context(), t.OutletID, t.UPIID),
	})
}

// activeDevice is the signed-in guest, or an answer already written.
func (h *Handler) activeDevice(w http.ResponseWriter, r *http.Request) *device {
	noStore(w)
	d, err := h.currentDevice(r)
	if err != nil {
		httpx.Fail(w, err)
		return nil
	}
	if d == nil || d.SessStatus != "active" || d.Status != "active" {
		httpx.Error(w, http.StatusForbidden, "your session has ended. Please scan the QR code again")
		return nil
	}
	return d
}

// Checkout: POST /qr/checkout. Saves the priced cart and opens the payment. The table comes from the phone's session.
func (h *Handler) Checkout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items  []orders.ItemReq `json:"items"`
		Method string           `json:"method"`
		Total  int64            `json:"total"` // what the guest saw; refused if the price changed meanwhile
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	d := h.activeDevice(w, r)
	if d == nil {
		return
	}
	if !h.limiter.allow("order:"+d.ID, 8, time.Minute) || !h.limiter.allow("orderip:"+ip(r), 20, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "slow down a little")
		return
	}
	if err := checkCart(in.Items); err != nil {
		h.fail(w, err)
		return
	}
	var enabled, payFirst, blocked bool
	var upiID, tname string
	if err := h.DB.QueryRow(r.Context(), `
		SELECT o.qr_enabled AND o.status IN ('trial','active') AND t.is_active, o.qr_pay_first, t.status='blocked', COALESCE(o.upi_id,''), t.name
		FROM catalog.dining_tables t JOIN core.outlets o ON o.id=t.outlet_id WHERE t.id=$1::bigint`, d.TableID).Scan(&enabled, &payFirst, &blocked, &upiID, &tname); err != nil {
		httpx.Fail(w, err)
		return
	}
	if !enabled || !payFirst || blocked || !auth.FeatureOn(r.Context(), h.DB, d.BrandID, "qr_ordering") {
		httpx.Error(w, http.StatusConflict, "paying from your phone is not available at this table right now. Please ask your waiter")
		return
	}
	allowed := false
	for _, m := range h.methods(r.Context(), d.OutletID, upiID) {
		allowed = allowed || m == in.Method
	}
	if !allowed {
		httpx.Error(w, http.StatusBadRequest, "this way of paying is not available. Please choose another one")
		return
	}
	q, err := orders.QuoteItems(r.Context(), h.DB, d.BrandID, d.OutletID, in.Items)
	if err != nil {
		h.fail(w, err)
		return
	}
	total, err := q.Total()
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if total.GrandTotal != in.Total {
		httpx.Error(w, http.StatusConflict, "a price has just changed. Please check the new total")
		return
	}
	if total.GrandTotal < 100 {
		httpx.Error(w, http.StatusBadRequest, "this order has nothing to pay. Please order with your waiter")
		return
	}

	var gatewayOrder *string
	if in.Method == "online" {
		g, err := h.gateway(r.Context(), d.OutletID)
		if err == nil && g != nil {
			var id string
			if id, err = g.CreateOrder(r.Context(), total.GrandTotal, fmt.Sprintf("qr-%s-%d", d.ID, time.Now().Unix())); err == nil {
				gatewayOrder = &id
			}
		}
		if gatewayOrder == nil {
			log.Printf("qr checkout: online payment could not start: %v", err)
			httpx.Error(w, http.StatusBadGateway, "online payment is not working right now. Please try again or pay at the counter")
			return
		}
	}
	raw, err := json.Marshal(q)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `SELECT 1 FROM qr.device_sessions WHERE id=$1::bigint FOR UPDATE`, d.ID); err != nil { // a double tap waits here
		httpx.Fail(w, err)
		return
	}
	var claimed bool
	err = tx.QueryRow(r.Context(), `SELECT claimed_at IS NOT NULL FROM qr.checkouts WHERE device_session_id=$1::bigint AND status='pending' FOR UPDATE`, d.ID).Scan(&claimed)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, err)
		return
	}
	if claimed {
		httpx.Error(w, http.StatusConflict, "your last payment is still being checked. Please wait a moment")
		return
	}
	// a replaced online payment is still watched (RunPayments): if the guest did pay it, that order goes out too
	if _, err := tx.Exec(r.Context(), `UPDATE qr.checkouts SET status='cancelled' WHERE device_session_id=$1::bigint AND status='pending'`, d.ID); err != nil {
		httpx.Fail(w, err)
		return
	}
	var id string
	if err := tx.QueryRow(r.Context(), `
		INSERT INTO qr.checkouts (outlet_id, table_id, device_session_id, method, quote, amount, gateway_order_id)
		VALUES ($1::bigint,$2::bigint,$3::bigint,$4,$5,$6,$7) RETURNING id::text`,
		d.OutletID, d.TableID, d.ID, in.Method, raw, total.GrandTotal, gatewayOrder).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	if in.Method == "counter" {
		h.askCashier(r.Context(), d.OutletID, id, tname, total.GrandTotal, "wants to pay at the counter")
	}
	h.N.Event(d.OutletID, []string{"cashier"}, "qr.updated", map[string]any{"checkout_id": id})
	h.State(w, r)
}

func rupees(paise int64) string {
	if paise%100 == 0 {
		return fmt.Sprintf("₹%d", paise/100)
	}
	return fmt.Sprintf("₹%.2f", float64(paise)/100)
}

func (h *Handler) askCashier(ctx context.Context, outletID, id, table string, amount int64, what string) {
	h.N.Send(ctx, outletID, []string{"cashier"}, "qr.payment", "Table "+table+": "+rupees(amount)+" to confirm",
		"The guest "+what+". Confirm it in QR guests to send the order to the kitchen", map[string]any{"checkout_id": id})
}

// CheckoutCheck: POST /qr/checkout/check. "I think I paid, please look": we ask Razorpay about this phone's own payment.
func (h *Handler) CheckoutCheck(w http.ResponseWriter, r *http.Request) {
	d := h.activeDevice(w, r)
	if d == nil {
		return
	}
	if !h.limiter.allow("check:"+d.ID, 20, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "slow down a little")
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `SELECT id::text FROM qr.checkouts WHERE device_session_id=$1::bigint AND method='online' AND status='pending'`, d.ID).Scan(&id)
	if err == nil {
		if err := h.settle(r.Context(), id); err != nil {
			log.Printf("qr payment %s: %v", id, err) // the background check tries again
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, err)
		return
	}
	h.State(w, r)
}

// CheckoutClaim: the guest paid to the UPI id and says so; the cashier is asked to check their UPI app.
func (h *Handler) CheckoutClaim(w http.ResponseWriter, r *http.Request) {
	d := h.activeDevice(w, r)
	if d == nil {
		return
	}
	var id, table string
	var amount int64
	err := h.DB.QueryRow(r.Context(), `
		UPDATE qr.checkouts c SET claimed_at=now() FROM catalog.dining_tables t
		WHERE t.id=c.table_id AND c.device_session_id=$1::bigint AND c.method='upi' AND c.status='pending' AND c.claimed_at IS NULL
		RETURNING c.id::text, c.amount, t.name`, d.ID).Scan(&id, &amount, &table)
	if err == nil {
		h.askCashier(r.Context(), d.OutletID, id, table, amount, "says it is paid by UPI")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, err)
		return
	}
	h.State(w, r)
}

// CheckoutCancel: back to the cart.
func (h *Handler) CheckoutCancel(w http.ResponseWriter, r *http.Request) {
	d := h.activeDevice(w, r)
	if d == nil {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE qr.checkouts SET status='cancelled' WHERE device_session_id=$1::bigint AND status='pending' AND claimed_at IS NULL`, d.ID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() > 0 {
		h.N.Event(d.OutletID, []string{"cashier"}, "qr.updated", nil)
	}
	h.State(w, r)
}

// PushSubscribe: POST /qr/push. "Tell me when my order is ready", even with the phone locked.
func (h *Handler) PushSubscribe(w http.ResponseWriter, r *http.Request) {
	var in push.Subscription
	if !httpx.Decode(w, r, &in) {
		return
	}
	d := h.activeDevice(w, r)
	if d == nil {
		return
	}
	if !h.limiter.allow("push:"+d.ID, 10, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "slow down a little")
		return
	}
	if h.N.Push == nil || !in.Valid() {
		httpx.Error(w, http.StatusBadRequest, "this browser's notifications are not supported")
		return
	}
	if err := h.N.Push.SaveGuest(r.Context(), d.ID, in); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// paidState fills GET /qr/session for a pay-first table: this phone's own orders and its open payment.
func (h *Handler) paidState(r *http.Request, d *device, resp map[string]any) error {
	rows, err := h.DB.Query(r.Context(), `
		SELECT k.kot_no, k.status, COALESCE((SELECT c.amount FROM qr.checkouts c WHERE c.kot_id=k.id),0),
		       COALESCE((SELECT jsonb_agg(jsonb_build_object('name', i.name, 'qty', i.quantity, 'status', i.status, 'variant_name', COALESCE(i.variant_name,''), 'modifiers', i.modifiers) ORDER BY i.id)
		                 FROM pos.order_items i WHERE i.kot_id=k.id), '[]'::jsonb)
		FROM pos.kots k WHERE k.device_session_id=$1::bigint AND k.status <> 'cancelled' ORDER BY k.id DESC LIMIT 20`, d.ID)
	if err != nil {
		return err
	}
	type kot struct {
		No     int             `json:"no"`
		Status string          `json:"status"`
		Paid   int64           `json:"paid"`
		Items  json.RawMessage `json:"items"`
	}
	list := []kot{}
	for rows.Next() {
		var k kot
		if err := rows.Scan(&k.No, &k.Status, &k.Paid, &k.Items); err != nil {
			rows.Close()
			return err
		}
		list = append(list, k)
	}
	rows.Close()
	resp["orders"], resp["pay_first"] = list, true

	var id, method, status, upi string
	var amount int64
	var claimed, declined bool
	var gatewayOrder, keyID *string
	err = h.DB.QueryRow(r.Context(), `
		SELECT c.id::text, c.method, c.status, c.amount, c.claimed_at IS NOT NULL, c.gateway_order_id, g.key_id, COALESCE(o.upi_id,''),
		       c.status='cancelled' AND c.confirmed_by IS NOT NULL AND c.created_at > now() - interval '30 minutes'
		FROM qr.checkouts c JOIN core.outlets o ON o.id=c.outlet_id LEFT JOIN core.payment_gateways g ON g.outlet_id=c.outlet_id
		WHERE c.device_session_id=$1::bigint ORDER BY c.id DESC LIMIT 1`, d.ID).Scan(&id, &method, &status, &amount, &claimed, &gatewayOrder, &keyID, &upi, &declined)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if status == "pending" {
		co := map[string]any{"ref": id, "method": method, "amount": amount, "claimed": claimed}
		if method == "online" {
			co["gateway_order"], co["key_id"] = gatewayOrder, keyID
		}
		if method == "upi" {
			co["upi_id"] = upi
		}
		resp["checkout"] = co
	}
	if declined {
		resp["declined"] = id
	}
	return nil
}

// ======================= money confirmed -> kitchen =======================

type payer struct {
	Method, Reference string
	UserID, ShiftID   *string
}

// fulfil creates the order exactly once (the checkout row is locked) and tells the kitchen, the manager and the guest's page.
func (h *Handler) fulfil(ctx context.Context, id string, p payer) error {
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status, outlet, brand, table, dev, guest string
	var raw []byte
	var amount int64
	err = tx.QueryRow(ctx, `
		SELECT c.status, c.outlet_id::text, o.brand_id::text, c.table_id::text, c.device_session_id::text, COALESCE(d.guest_name,''), c.quote, c.amount
		FROM qr.checkouts c JOIN core.outlets o ON o.id=c.outlet_id JOIN qr.device_sessions d ON d.id=c.device_session_id
		WHERE c.id=$1::bigint FOR UPDATE OF c`, id).Scan(&status, &outlet, &brand, &table, &dev, &guest, &raw, &amount)
	if err != nil {
		return err
	}
	if status == "paid" || (status != "pending" && p.UserID != nil) {
		if p.UserID != nil {
			return orders.UserErr(409, "this payment was already handled")
		}
		return nil // the page and the background check may both find the same online payment
	}
	var q orders.Quote
	if err := json.Unmarshal(raw, &q); err != nil {
		return err
	}
	res, err := orders.PlacePaid(ctx, tx, orders.PaidParams{OutletID: outlet, BrandID: brand, TableID: table, DeviceSessionID: dev, CustomerName: guest,
		Quote: &q, Amount: amount, Method: p.Method, Reference: p.Reference, UserID: p.UserID, ShiftID: p.ShiftID})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE qr.checkouts SET status='paid', paid_at=now(), order_id=$2::bigint, kot_id=$3::bigint, confirmed_by=$4::bigint WHERE id=$1::bigint`,
		id, res.OrderID, res.KotID, p.UserID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	data := map[string]any{"kot_id": res.KotID, "order_id": res.OrderID}
	h.N.Send(ctx, outlet, []string{"kitchen"}, "kot.new", "New order: "+res.Label, fmt.Sprintf("KOT #%d, %d item(s), paid", res.KotNo, res.ItemCount), data)
	h.N.Send(ctx, outlet, []string{"manager", "owner"}, "qr.paid", "New paid order: "+res.Label,
		fmt.Sprintf("KOT #%d, %d item(s), %s paid. Sent to the kitchen", res.KotNo, res.ItemCount, rupees(amount)), data)
	h.N.Event(outlet, nil, "kot.updated", data)
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", data)
	h.N.Event(outlet, []string{"cashier"}, "qr.updated", map[string]any{"checkout_id": id})
	return nil
}

// settle asks Razorpay about one online checkout and sends the order out if it is paid.
func (h *Handler) settle(ctx context.Context, id string) error {
	var outlet, gatewayOrder string
	var amount int64
	if err := h.DB.QueryRow(ctx, `UPDATE qr.checkouts SET checked_at=now() WHERE id=$1::bigint AND method='online' RETURNING outlet_id::text, gateway_order_id, amount`, id).
		Scan(&outlet, &gatewayOrder, &amount); err != nil {
		return err
	}
	g, err := h.gateway(ctx, outlet)
	if err != nil {
		return err
	}
	if g == nil {
		return errors.New("the outlet has no payment gateway any more")
	}
	pay, err := g.PaidWith(ctx, gatewayOrder, amount)
	if err != nil || pay == nil {
		return err
	}
	return h.fulfil(ctx, id, payer{Method: pay.PosMethod(), Reference: pay.ID})
}

// RunPayments finds online payments whose guest closed the page before we heard about it, and tidies up:
// unpaid carts expire, and a table is freed when its QR session has run out.
func (h *Handler) RunPayments(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.sweep(ctx)
		}
	}
}

func (h *Handler) sweep(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// asked often at first, then less and less, for one day (also after the guest went back to the cart)
	rows, err := h.DB.Query(ctx, `
		SELECT id::text FROM qr.checkouts WHERE method='online' AND status <> 'paid' AND created_at BETWEEN now() - interval '1 day' AND now() - interval '15 seconds'
		  AND (checked_at IS NULL OR now() - checked_at > greatest(interval '10 seconds', (now() - created_at) / 5)) ORDER BY checked_at NULLS FIRST LIMIT 20`)
	if err != nil {
		log.Printf("qr payments: %v", err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		log.Printf("qr payments: %v", err)
		return
	}
	for _, id := range ids {
		if err := h.settle(ctx, id); err != nil {
			log.Printf("qr payment %s: %v", id, err)
		}
	}
	_, _ = h.DB.Exec(ctx, `UPDATE qr.checkouts SET status='cancelled' WHERE status='pending'
		AND created_at < now() - CASE WHEN method='online' THEN interval '30 minutes' ELSE interval '3 hours' END`)
	_, _ = h.DB.Exec(ctx, `
		WITH gone AS (UPDATE qr.table_sessions SET status='closed', closed_at=now() WHERE status IN ('pending','active') AND expires_at < now() RETURNING table_id)
		UPDATE catalog.dining_tables t SET status='free' FROM gone WHERE t.id=gone.table_id AND t.status='occupied'
		  AND NOT EXISTS (SELECT 1 FROM pos.orders o WHERE o.table_id=t.id AND o.status IN ('open','billed'))
		  AND NOT EXISTS (SELECT 1 FROM pos.orders o JOIN pos.kots k ON k.order_id=o.id WHERE o.table_id=t.id AND o.source='qr' AND k.status IN ('new','preparing','ready'))`)
}

// ======================= cashier: confirm UPI / counter payments =======================

type checkoutRow struct {
	ID        string             `json:"id"`
	Table     string             `json:"table_name"`
	Guest     string             `json:"guest_name"`
	Method    string             `json:"method"`
	Amount    int64              `json:"amount"`
	Claimed   bool               `json:"claimed"`
	CreatedAt time.Time          `json:"created_at"`
	Items     []orders.QuoteLine `json:"items"`
}

// Checkouts lists the payments a cashier has to confirm (online ones confirm themselves).
func (h *Handler) Checkouts(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT c.id::text, t.name, COALESCE(d.guest_name,''), c.method, c.amount, c.claimed_at IS NOT NULL, c.created_at, c.quote
		FROM qr.checkouts c JOIN catalog.dining_tables t ON t.id=c.table_id JOIN qr.device_sessions d ON d.id=c.device_session_id
		WHERE c.outlet_id=$1::bigint AND c.status='pending' AND c.method <> 'online' ORDER BY c.created_at`, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []checkoutRow{}
	for rows.Next() {
		var c checkoutRow
		var raw []byte
		var q orders.Quote
		if err := rows.Scan(&c.ID, &c.Table, &c.Guest, &c.Method, &c.Amount, &c.Claimed, &c.CreatedAt, &raw); err != nil {
			httpx.Fail(w, err)
			return
		}
		if err := json.Unmarshal(raw, &q); err != nil {
			httpx.Fail(w, err)
			return
		}
		c.Items = q.Lines
		out = append(out, c)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// mine checks that the checkout belongs to the cashier's outlet and still waits.
func (h *Handler) mine(r *http.Request, id string) error {
	var status string
	err := h.DB.QueryRow(r.Context(), `SELECT status FROM qr.checkouts WHERE id=$1::bigint AND outlet_id=$2::bigint AND method <> 'online'`, id, auth.OutletID(r.Context())).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return orders.UserErr(404, "payment not found")
	} else if err != nil {
		return err
	}
	if status != "pending" {
		return orders.UserErr(409, "this payment was already handled, or the guest changed the order")
	}
	return nil
}

func (h *Handler) CheckoutConfirm(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Method    string `json:"method"`
		Reference string `json:"reference"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reference = strings.TrimSpace(in.Reference)
	if (in.Method != "cash" && in.Method != "upi" && in.Method != "card" && in.Method != "other") || len(in.Reference) > 60 {
		httpx.Error(w, http.StatusBadRequest, "payment method must be cash, upi, card or other")
		return
	}
	user, outlet := auth.FromContext(r.Context()).Subject, auth.OutletID(r.Context())
	err := h.mine(r, id)
	var shift string
	if err == nil {
		shift, err = orders.OpenShift(r.Context(), h.DB, outlet, user)
	}
	if err == nil {
		err = h.fulfil(r.Context(), id, payer{Method: in.Method, Reference: in.Reference, UserID: &user, ShiftID: &shift})
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) CheckoutReject(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	c, outlet := auth.FromContext(r.Context()), auth.OutletID(r.Context())
	if err := h.mine(r, id); err != nil {
		h.fail(w, err)
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE qr.checkouts SET status='cancelled', confirmed_by=$2::bigint WHERE id=$1::bigint AND status='pending'`, id, c.Subject)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusConflict, "this payment was already handled")
		return
	}
	h.audit(r.Context(), c.BrandID, outlet, c.Subject, "qr.payment_declined", "qr_checkout", id, nil)
	h.N.Event(outlet, []string{"cashier"}, "qr.updated", map[string]any{"checkout_id": id})
	w.WriteHeader(http.StatusNoContent)
}
