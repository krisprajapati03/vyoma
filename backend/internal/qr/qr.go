// Package qr is the customer's table QR ordering. Everything here is PUBLIC (no staff login), so it defends itself:
//
//  1. the QR holds a long random token, never a table number, and staff can regenerate it any time;
//  2. ordering needs a table SESSION that STAFF approve, and it ends when the bill is paid, so an old photo is useless;
//  3. every phone gets its own random device cookie (stored only as a hash); the table is ALWAYS taken from that
//     session, never from the request, so nobody can order for another table;
//  4. more guests join with the 4-digit table PIN (wrong PINs are rate-limited);
//  5. orders wait for staff approval (unless the outlet turns auto-accept on) and are size/rate limited.
//
// With outlets.qr_pay_first (checkout.go) the PAYMENT replaces 2, 4 and 5: nothing reaches the kitchen before the money
// is confirmed by the gateway or a cashier, and every phone sees only its own orders.
package qr

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/catalog"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/notify"
	"github.com/crew/online-pos/backend/internal/orders"
	"github.com/crew/online-pos/backend/internal/razorpay"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	cookieName  = "qr_dev"
	sessionLife = 4 * time.Hour
)

type Handler struct {
	DB      *pgxpool.Pool
	Orders  *orders.Handler
	N       *notify.Notifier
	limiter *limiter
	vault   *razorpay.Vault
	rzpURL  string
}

func New(db *pgxpool.Pool, o *orders.Handler, n *notify.Notifier, v *razorpay.Vault, razorpayURL string) *Handler {
	return &Handler{DB: db, Orders: o, N: n, limiter: newLimiter(), vault: v, rzpURL: razorpayURL}
}

// ---------------- tiny in-memory rate limiter (per process) ----------------

type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{hits: map[string][]time.Time{}} }

// allow records a hit and says whether the key is still under max hits per window.
func (l *limiter) allow(key string, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	if len(l.hits) > 20000 { // keep memory bounded
		for k, v := range l.hits {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > window {
				delete(l.hits, k)
			}
		}
	}
	return true
}

func (l *limiter) count(key string, window time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, t := range l.hits[key] {
		if time.Since(t) < window {
			n++
		}
	}
	return n
}

func ip(r *http.Request) string {
	h := r.RemoteAddr
	if i := strings.LastIndex(h, ":"); i > 0 {
		h = h[:i]
	}
	return h
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

func (h *Handler) fail(w http.ResponseWriter, err error) {
	if ue, ok := orders.AsUserError(err); ok {
		httpx.Error(w, ue.Status, ue.Msg)
		return
	}
	httpx.Fail(w, err)
}

func randomPIN() string {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return "4821"
	}
	return fmt.Sprintf("%04d", n.Int64())
}

// ======================= table lookup =======================

type tableInfo struct {
	TableID, TableName, OutletID, BrandID, OutletName string
	QREnabled, AutoAccept, ShowFoodType               bool
	UPIID, TaxMode, PriceMode, Accent                 string
	PayFirst                                          bool
}

func (h *Handler) tableByToken(r *http.Request, token string) (*tableInfo, error) {
	if len(token) < 20 || len(token) > 80 {
		return nil, orders.UserErr(404, "this QR code is not valid")
	}
	t := &tableInfo{}
	err := h.DB.QueryRow(r.Context(), `
		SELECT t.id::text, t.name, o.id::text, o.brand_id::text, o.name, o.qr_enabled, o.qr_auto_accept,
		       COALESCE(o.upi_id,''), o.tax_mode, o.price_mode, b.show_food_type, o.qr_accent, o.qr_pay_first
		FROM catalog.dining_tables t JOIN core.outlets o ON o.id=t.outlet_id JOIN core.brands b ON b.id=o.brand_id
		WHERE t.qr_token=$1 AND t.is_active AND o.status IN ('trial','active')`, token).
		Scan(&t.TableID, &t.TableName, &t.OutletID, &t.BrandID, &t.OutletName, &t.QREnabled, &t.AutoAccept, &t.UPIID, &t.TaxMode, &t.PriceMode, &t.ShowFoodType, &t.Accent, &t.PayFirst)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, orders.UserErr(404, "this QR code is not valid")
	}
	if err == nil && !auth.FeatureOn(r.Context(), h.DB, t.BrandID, "qr_ordering") {
		t.QREnabled = false // the plan does not include QR ordering: the menu may be viewed, ordering is off
	}
	return t, err
}

type menuCat struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type menuItem struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	Name       string `json:"name"`
	Desc       string `json:"description"`
	FoodType   string `json:"food_type"`
	Price      int64  `json:"price"`
	SoldBy     string `json:"sold_by"`
	Variants   any    `json:"variants"`  // sizes (Half / Full), each with its full price
	GroupIDs   any    `json:"group_ids"` // add-on groups, listed once in "modifier_groups"
	Image      string `json:"image"`     // photo link, "" = none
}

func (h *Handler) menu(r *http.Request, brandID, outletID string) ([]menuCat, []menuItem, any, error) {
	cats, items, err := h.menuBase(r, brandID, outletID)
	if err != nil {
		return nil, nil, nil, err
	}
	variants, links, groups, err := catalog.MenuOptions(r.Context(), h.DB, brandID)
	if err != nil {
		return nil, nil, nil, err
	}
	used := map[string]bool{}
	for i := range items {
		v := variants[items[i].ID]
		if v == nil {
			items[i].Variants = []struct{}{}
		} else {
			items[i].Variants = v
		}
		g := links[items[i].ID]
		if g == nil {
			g = []string{}
		}
		items[i].GroupIDs = g
		for _, id := range g {
			used[id] = true
		}
	}
	sent := []any{}
	for _, g := range groups {
		if used[g.ID] && len(g.Modifiers) > 0 {
			sent = append(sent, g)
		}
	}
	return cats, items, sent, nil
}

func (h *Handler) menuBase(r *http.Request, brandID, outletID string) ([]menuCat, []menuItem, error) {
	cats := []menuCat{}
	rows, err := h.DB.Query(r.Context(), `
		SELECT c.id::text, c.name FROM catalog.categories c WHERE c.brand_id=$1::bigint AND c.is_active
		  AND EXISTS (SELECT 1 FROM catalog.items i WHERE i.category_id=c.id AND i.is_active) ORDER BY c.sort_order, c.name`, brandID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var c menuCat
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		cats = append(cats, c)
	}
	rows.Close()
	items := []menuItem{}
	irows, err := h.DB.Query(r.Context(), `
		SELECT i.id::text, i.category_id::text, i.name, COALESCE(i.description,''), i.food_type, COALESCE(oi.price, i.price), i.sold_by, ''||`+catalog.ImageURLExpr+`
		FROM catalog.items i JOIN catalog.categories c ON c.id=i.category_id AND c.is_active
		LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$2::bigint
		WHERE i.brand_id=$1::bigint AND i.is_active AND COALESCE(oi.is_available,true) ORDER BY i.sort_order, i.name`, brandID, outletID)
	if err != nil {
		return nil, nil, err
	}
	defer irows.Close()
	for irows.Next() {
		var it menuItem
		if err := irows.Scan(&it.ID, &it.CategoryID, &it.Name, &it.Desc, &it.FoodType, &it.Price, &it.SoldBy, &it.Image); err != nil {
			return nil, nil, err
		}
		items = append(items, it)
	}
	return cats, items, irows.Err()
}

// ======================= device (cookie) =======================

type device struct {
	ID, SessionID, Status, SessStatus, TableID, OutletID, BrandID, Pin string
	IsOwner                                                            bool
	LockedUntil                                                        *time.Time
	Expires                                                            time.Time
}

// currentDevice reads the signed-in guest from the cookie. A revoked device or a closed / expired session is "nobody".
func (h *Handler) currentDevice(r *http.Request) (*device, error) {
	ck, err := r.Cookie(cookieName)
	if err != nil || ck.Value == "" {
		return nil, nil
	}
	d := &device{}
	err = h.DB.QueryRow(r.Context(), `
		SELECT ds.id::text, ds.session_id::text, ds.status, ts.status, ts.table_id::text, ts.outlet_id::text, o.brand_id::text,
		       ts.table_pin, ds.is_owner, ds.locked_until, ts.expires_at
		FROM qr.device_sessions ds JOIN qr.table_sessions ts ON ts.id=ds.session_id JOIN core.outlets o ON o.id=ts.outlet_id
		WHERE ds.token_hash=$1`, auth.HashToken(ck.Value)).
		Scan(&d.ID, &d.SessionID, &d.Status, &d.SessStatus, &d.TableID, &d.OutletID, &d.BrandID, &d.Pin, &d.IsOwner, &d.LockedUntil, &d.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if d.Status == "revoked" || d.SessStatus == "closed" || d.SessStatus == "rejected" || time.Now().After(d.Expires) {
		return nil, nil
	}
	_, _ = h.DB.Exec(r.Context(), `UPDATE qr.device_sessions SET last_seen_at=now() WHERE id=$1::bigint`, d.ID)
	return d, nil
}

func (h *Handler) setCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/api/qr", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: int(sessionLife.Seconds()),
	})
}

// ======================= GET /qr/t/{token}: open the QR =======================

func (h *Handler) Info(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if !h.limiter.allow("info:"+ip(r), 300, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "too many requests, please wait a moment")
		return
	}
	t, err := h.tableByToken(r, chi.URLParam(r, "token"))
	if err != nil {
		h.fail(w, err)
		return
	}
	resp := map[string]any{"outlet": t.OutletName, "table": t.TableName, "ordering_enabled": t.QREnabled,
		"taxes_extra": t.TaxMode == "regular_gst" && t.PriceMode == "exclusive", "show_food_type": t.ShowFoodType,
		"accent": t.Accent, "pay_first": t.PayFirst}
	if t.QREnabled {
		cats, items, groups, err := h.menu(r, t.BrandID, t.OutletID)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if h.N.Push != nil {
			resp["push_key"] = h.N.Push.PublicKey
		}
		resp["categories"], resp["items"], resp["modifier_groups"] = cats, items, groups
	}
	if d, _ := h.currentDevice(r); d != nil && d.TableID == t.TableID {
		resp["joined"] = true
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// ======================= POST /qr/t/{token}/join =======================

func (h *Handler) Join(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in struct {
		GuestName string `json:"guest_name"`
		PIN       string `json:"pin"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.GuestName = strings.TrimSpace(in.GuestName)
	if len(in.GuestName) > 40 {
		httpx.Error(w, http.StatusBadRequest, "name is too long")
		return
	}
	if !h.limiter.allow("join:"+ip(r), 12, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "too many attempts, please wait a minute")
		return
	}
	t, err := h.tableByToken(r, chi.URLParam(r, "token"))
	if err != nil {
		h.fail(w, err)
		return
	}
	if !t.QREnabled {
		httpx.Error(w, http.StatusForbidden, "QR ordering is not available at this restaurant")
		return
	}
	// already in? (page refresh)
	if d, _ := h.currentDevice(r); d != nil && d.TableID == t.TableID {
		httpx.JSON(w, http.StatusOK, map[string]any{"status": d.Status, "session": d.SessStatus})
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	// lock the table row so two phones scanning at once cannot create two sessions
	if _, err := tx.Exec(r.Context(), `SELECT 1 FROM catalog.dining_tables WHERE id=$1::bigint FOR UPDATE`, t.TableID); err != nil {
		httpx.Fail(w, err)
		return
	}
	_, _ = tx.Exec(r.Context(), `UPDATE qr.table_sessions SET status='closed', closed_at=now() WHERE table_id=$1::bigint AND status IN ('pending','active') AND expires_at < now()`, t.TableID)

	if t.PayFirst {
		// no approval and no PIN: the phone can only look at the menu and pay, and sees only its own orders
		if _, err := tx.Exec(r.Context(), `UPDATE qr.table_sessions SET status='active' WHERE table_id=$1::bigint AND status='pending'`, t.TableID); err != nil {
			httpx.Fail(w, err)
			return
		}
	}

	var sessionID, sessStatus, pin string
	err = tx.QueryRow(r.Context(), `SELECT id::text, status, table_pin FROM qr.table_sessions WHERE table_id=$1::bigint AND status IN ('pending','active')`, t.TableID).
		Scan(&sessionID, &sessStatus, &pin)
	isOwner := false
	devStatus := "pending"
	switch {
	case errors.Is(err, pgx.ErrNoRows): // first guest: ask staff to approve
		pin = randomPIN()
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO qr.table_sessions (outlet_id, table_id, table_pin, guest_name, expires_at)
			VALUES ($1::bigint,$2::bigint,$3,NULLIF($4,''),$5) RETURNING id::text`,
			t.OutletID, t.TableID, pin, in.GuestName, time.Now().Add(sessionLife)).Scan(&sessionID); err != nil {
			httpx.Fail(w, err)
			return
		}
		isOwner, sessStatus = true, "pending"
		if t.PayFirst {
			if _, err := tx.Exec(r.Context(), `UPDATE qr.table_sessions SET status='active' WHERE id=$1::bigint`, sessionID); err != nil {
				httpx.Fail(w, err)
				return
			}
			devStatus, sessStatus = "active", "active"
		}
	case err != nil:
		httpx.Fail(w, err)
		return
	case sessStatus == "pending":
		httpx.Error(w, http.StatusConflict, "this table is waiting for staff to approve the first guest. Please ask your waiter")
		return
	case t.PayFirst:
		devStatus = "active"
	default: // active session: more friends join with the table PIN
		key := "pin:" + sessionID + ":" + ip(r)
		if h.limiter.count(key, 10*time.Minute) >= 5 {
			httpx.Error(w, http.StatusTooManyRequests, "too many wrong PINs. Ask your waiter")
			return
		}
		if subtle.ConstantTimeCompare([]byte(in.PIN), []byte(pin)) != 1 {
			h.limiter.allow(key, 1000, 10*time.Minute) // record the miss
			httpx.Error(w, http.StatusForbidden, "wrong table PIN. The first guest can see it on their phone")
			return
		}
		devStatus = "active"
	}

	token, hash, err := auth.NewOpaqueToken()
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "server error")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO qr.device_sessions (session_id, token_hash, ip, user_agent, status, is_owner, guest_name)
		VALUES ($1::bigint,$2,$3,left($4,200),$5,$6,NULLIF($7,''))`, sessionID, hash, ip(r), r.UserAgent(), devStatus, isOwner, in.GuestName); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.setCookie(w, r, token)
	if isOwner && !t.PayFirst {
		name := in.GuestName
		if name == "" {
			name = "A guest"
		}
		h.N.Send(r.Context(), t.OutletID, []string{"cashier", "waiter"}, "qr.request",
			"Table "+t.TableName+": "+name+" scanned the QR", "Approve so the guests can order",
			map[string]any{"session_id": sessionID, "table": t.TableName})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"status": devStatus, "session": sessStatus})
}

// ======================= GET /qr/session: live state for the guest =======================

func (h *Handler) State(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	// guests on the restaurant Wi-Fi all share one IP address, so each phone has its own limit and the shared one is wide
	phone := ""
	if ck, err := r.Cookie(cookieName); err == nil {
		phone = auth.HashToken(ck.Value)
	}
	if !h.limiter.allow("state:"+phone+ip(r), 60, time.Minute) || !h.limiter.allow("stateip:"+ip(r), 3000, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	d, err := h.currentDevice(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if d == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"state": "none"}) // never joined, ended, or paid
		return
	}
	var outlet, table, upi string
	var payFirst bool
	_ = h.DB.QueryRow(r.Context(), `SELECT o.name, t.name, COALESCE(o.upi_id,''), o.qr_pay_first FROM catalog.dining_tables t JOIN core.outlets o ON o.id=t.outlet_id WHERE t.id=$1::bigint`, d.TableID).Scan(&outlet, &table, &upi, &payFirst)
	resp := map[string]any{"state": d.SessStatus, "device": d.Status, "is_owner": d.IsOwner, "outlet": outlet, "table": table}
	if payFirst && d.SessStatus == "active" && d.Status == "active" {
		if err := h.paidState(r, d, resp); err != nil {
			httpx.Fail(w, err)
			return
		}
	} else if d.SessStatus == "active" && d.Status == "active" {
		if d.IsOwner {
			resp["table_pin"] = d.Pin // the first guest shares this with friends
		}
		var orderID string
		err := h.DB.QueryRow(r.Context(), `SELECT id::text FROM pos.orders WHERE table_id=$1::bigint AND status IN ('open','billed') ORDER BY created_at LIMIT 1`, d.TableID).Scan(&orderID)
		if err == nil {
			ov, err := orders.LoadOrder(r.Context(), h.DB, d.OutletID, orderID)
			if err != nil {
				httpx.Fail(w, err)
				return
			}
			type gi struct {
				Name   string `json:"name"`
				Qty    int    `json:"qty"`
				Status string `json:"status"`
				Weight *int   `json:"weight_g,omitempty"`

				Variant string           `json:"variant_name,omitempty"`
				Mods    []orders.ModView `json:"modifiers,omitempty"`
			}
			type gk struct {
				No     int    `json:"no"`
				Status string `json:"status"`
				Items  []gi   `json:"items"`
			}
			kots := []gk{}
			for _, k := range ov.Kots {
				if k.Status == "cancelled" {
					continue
				}
				g := gk{No: k.No, Status: k.Status}
				for _, it := range k.Items {
					g.Items = append(g.Items, gi{Name: it.Name, Qty: it.Qty, Status: it.Status, Weight: it.WeightG, Variant: it.VariantName, Mods: it.Modifiers})
				}
				kots = append(kots, g)
			}
			resp["orders"] = kots
			resp["bill_requested"] = ov.BillRequested
			if est, err := orders.Estimate(r.Context(), h.DB, orderID); err == nil {
				resp["estimate"] = map[string]any{"subtotal": est.Subtotal, "cgst": est.CGST, "sgst": est.SGST, "service_charge": est.ServiceCharge, "total": est.GrandTotal}
			}
			if ov.Bill != nil {
				bd, err := orders.BillFor(r.Context(), h.DB, d.OutletID, ov.Bill.ID)
				if err == nil {
					resp["bill"] = map[string]any{
						"invoice_no": bd.Bill.InvoiceNo, "document_type": bd.Bill.DocumentType, "lines": bd.Lines, "subtotal": bd.Bill.Subtotal,
						"discount": bd.Bill.DiscountAmount, "service_charge": bd.Bill.ServiceCharge, "cgst": bd.Bill.CGST, "sgst": bd.Bill.SGST,
						"round_off": bd.Bill.RoundOff, "total": bd.Bill.GrandTotal, "gst_rate_bp": bd.Bill.GSTRateBP,
						"upi_id": upi, "outlet": outlet,
					}
				}
			}
		}
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// ======================= POST /qr/order =======================

func (h *Handler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var in struct {
		Items []orders.ItemReq `json:"items"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	d, err := h.currentDevice(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if d == nil || d.SessStatus != "active" || d.Status != "active" {
		httpx.Error(w, http.StatusForbidden, "your table is not approved yet, or the session has ended")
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

	var autoAccept, payFirst bool
	if err := h.DB.QueryRow(r.Context(), `SELECT qr_auto_accept AND qr_enabled, qr_pay_first FROM core.outlets WHERE id=$1::bigint`, d.OutletID).Scan(&autoAccept, &payFirst); err != nil {
		httpx.Fail(w, err)
		return
	}
	if payFirst {
		httpx.Error(w, http.StatusConflict, "please pay first. Reload this page to see the payment options")
		return
	}
	status := "pending_approval"
	if autoAccept {
		status = "new"
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var pending int
	if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM pos.kots k JOIN pos.orders o ON o.id=k.order_id WHERE o.table_id=$1::bigint AND k.status='pending_approval'`, d.TableID).Scan(&pending); err != nil {
		httpx.Fail(w, err)
		return
	}
	if pending >= 3 {
		httpx.Error(w, http.StatusConflict, "your earlier orders are still waiting for the staff. Please wait")
		return
	}
	tableID := d.TableID
	res, err := orders.CreateKOT(r.Context(), tx, orders.KOTParams{
		OutletID: d.OutletID, BrandID: d.BrandID, TableID: &tableID, OrderType: "dine_in", OrderSource: "qr",
		KotSource: "qr", KotStatus: status, DeviceSessionID: &d.ID, Items: in.Items,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	if autoAccept {
		h.Orders.NotifyKOT(r, d.OutletID, res)
	} else {
		h.N.Send(r.Context(), d.OutletID, []string{"cashier", "waiter"}, "qr.order",
			"QR order: "+res.Label, fmt.Sprintf("%d item(s) waiting for approval", res.ItemCount), map[string]any{"kot_id": res.KotID, "order_id": res.OrderID})
	}
	h.N.Event(d.OutletID, []string{"cashier", "waiter"}, "table.updated", map[string]any{"order_id": res.OrderID})
	httpx.JSON(w, http.StatusCreated, map[string]any{"kot_no": res.KotNo, "status": status})
}

// ======================= POST /qr/request-bill =======================

func (h *Handler) RequestBill(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	d, err := h.currentDevice(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if d == nil || d.SessStatus != "active" || d.Status != "active" {
		httpx.Error(w, http.StatusForbidden, "your session has ended")
		return
	}
	if !h.limiter.allow("bill:"+d.ID, 4, time.Minute) {
		httpx.Error(w, http.StatusTooManyRequests, "the bill was already requested")
		return
	}
	var orderID string
	err = h.DB.QueryRow(r.Context(), `SELECT id::text FROM pos.orders WHERE table_id=$1::bigint AND status IN ('open','billed') ORDER BY created_at LIMIT 1`, d.TableID).Scan(&orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusConflict, "you have not ordered anything yet")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := h.Orders.RequestBillFor(r, d.OutletID, orderID); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ======================= staff side (needs qr.approve) =======================

type sessionRow struct {
	ID        string    `json:"id"`
	TableID   string    `json:"table_id"`
	TableName string    `json:"table_name"`
	Status    string    `json:"status"`
	Guest     string    `json:"guest_name"`
	Pin       string    `json:"table_pin"`
	Devices   int       `json:"devices"`
	OpenedAt  time.Time `json:"opened_at"`
}

// Sessions lists guests waiting for approval and the live QR tables (with the PIN to tell more friends).
func (h *Handler) Sessions(w http.ResponseWriter, r *http.Request) {
	var payFirst bool
	_ = h.DB.QueryRow(r.Context(), `SELECT qr_pay_first FROM core.outlets WHERE id=$1::bigint`, auth.OutletID(r.Context())).Scan(&payFirst)
	rows, err := h.DB.Query(r.Context(), `
		SELECT s.id::text, s.table_id::text, t.name, s.status, COALESCE(s.guest_name,''), s.table_pin,
		       (SELECT count(*) FROM qr.device_sessions d WHERE d.session_id=s.id AND d.status='active'), s.opened_at
		FROM qr.table_sessions s JOIN catalog.dining_tables t ON t.id=s.table_id
		WHERE s.outlet_id=$1::bigint AND s.status IN ('pending','active') AND s.expires_at > now() ORDER BY s.opened_at`, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []sessionRow{}
	for rows.Next() {
		var s sessionRow
		if err := rows.Scan(&s.ID, &s.TableID, &s.TableName, &s.Status, &s.Guest, &s.Pin, &s.Devices, &s.OpenedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		if s.Status == "pending" || payFirst {
			s.Pin = "" // shown only after approval; not used when every phone pays for itself
		}
		out = append(out, s)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, approve bool) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	c := auth.FromContext(r.Context())
	outlet := auth.OutletID(r.Context())
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var tableID, tname string
	err = tx.QueryRow(r.Context(), `
		SELECT s.table_id::text, t.name FROM qr.table_sessions s JOIN catalog.dining_tables t ON t.id=s.table_id
		WHERE s.id=$1::bigint AND s.outlet_id=$2::bigint AND s.status='pending' FOR UPDATE OF s`, id, outlet).Scan(&tableID, &tname)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusConflict, "this request was already handled")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	if approve {
		_, err = tx.Exec(r.Context(), `UPDATE qr.table_sessions SET status='active', approved_by=$2::bigint WHERE id=$1::bigint`, id, c.Subject)
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE qr.device_sessions SET status='active' WHERE session_id=$1::bigint AND status='pending'`, id)
		}
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE catalog.dining_tables SET status='occupied' WHERE id=$1::bigint AND status='free'`, tableID)
		}
	} else {
		_, err = tx.Exec(r.Context(), `UPDATE qr.table_sessions SET status='rejected', closed_at=now() WHERE id=$1::bigint`, id)
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE qr.device_sessions SET status='revoked' WHERE session_id=$1::bigint`, id)
		}
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	act := "qr.session_rejected"
	if approve {
		act = "qr.session_approved"
	}
	_, _ = tx.Exec(r.Context(), `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id) VALUES ($1::bigint,$2::bigint,$3::bigint,$4,'table_session',$5)`, c.BrandID, outlet, c.Subject, act, id)
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"table_id": tableID})
	h.N.Event(outlet, []string{"cashier", "waiter"}, "qr.updated", map[string]any{"session_id": id})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) { h.decide(w, r, true) }
func (h *Handler) Reject(w http.ResponseWriter, r *http.Request)  { h.decide(w, r, false) }

// Close ends a live QR session (guests left without ordering, or staff want to reset the table).
func (h *Handler) Close(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	outlet := auth.OutletID(r.Context())
	var tableID string
	err := h.DB.QueryRow(r.Context(), `
		UPDATE qr.table_sessions SET status='closed', closed_at=now()
		WHERE id=$1::bigint AND outlet_id=$2::bigint AND status IN ('pending','active') RETURNING table_id::text`, id, outlet).Scan(&tableID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "session not found or already closed")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	_, _ = h.DB.Exec(r.Context(), `UPDATE qr.device_sessions SET status='revoked' WHERE session_id=$1::bigint`, id)
	_, _ = h.DB.Exec(r.Context(), `UPDATE catalog.dining_tables SET status='free' WHERE id=$1::bigint AND status='occupied'
		AND NOT EXISTS (SELECT 1 FROM pos.orders WHERE table_id=dining_tables.id AND status IN ('open','billed'))`, tableID)
	_, _ = h.DB.Exec(r.Context(), `UPDATE qr.checkouts c SET status='cancelled' FROM qr.device_sessions d
		WHERE d.id=c.device_session_id AND d.session_id=$1::bigint AND c.status='pending'`, id)
	h.N.Event(outlet, []string{"cashier", "waiter"}, "table.updated", map[string]any{"table_id": tableID})
	h.N.Event(outlet, []string{"cashier", "waiter"}, "qr.updated", map[string]any{"session_id": id})
	w.WriteHeader(http.StatusNoContent)
}
