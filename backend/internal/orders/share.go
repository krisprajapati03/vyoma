package orders

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Sending a bill to the customer on WhatsApp.
//
// The cashier presses "Send on WhatsApp"; the app opens WhatsApp with a ready message that holds a link to the bill.
// The link carries a long random token (never the bill id), so it cannot be guessed. The page it opens is made by the
// server (no app, no login) and shows the same bill as the printed one.

// ShareBill makes (once) the secret link of a bill and returns it. Needs bill.generate or bill.reprint.
func (h *Handler) ShareBill(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	c := claims(r)
	outlet := outletOf(r)
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		httpx.Fail(w, err)
		return
	}
	fresh := base64.RawURLEncoding.EncodeToString(buf)
	var token string
	err := h.DB.QueryRow(r.Context(), `
		UPDATE pos.bills SET share_token = COALESCE(share_token, $3) WHERE id=$1::bigint AND outlet_id=$2::bigint AND status <> 'void' AND deleted_at IS NULL
		RETURNING share_token`, id, outlet, fresh).Scan(&token)
	if err == pgx.ErrNoRows {
		httpx.Error(w, http.StatusNotFound, "bill not found")
		return
	} else if err != nil {
		httpx.Fail(w, err)
		return
	}
	audit(r.Context(), h.DB, c.BrandID, outlet, c.Subject, "bill.share", "bill", id, nil)
	httpx.JSON(w, http.StatusOK, map[string]string{"path": "/api/public/bill/" + token})
}

// ---- public page ----

var shareLimiter = struct {
	sync.Mutex
	hits map[string][]time.Time
}{hits: map[string][]time.Time{}}

// shareAllowed lets one address open at most 40 bills a minute (a WhatsApp link is opened once or twice).
func shareAllowed(key string) bool {
	shareLimiter.Lock()
	defer shareLimiter.Unlock()
	now := time.Now()
	kept := shareLimiter.hits[key][:0]
	for _, t := range shareLimiter.hits[key] {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 40 {
		shareLimiter.hits[key] = kept
		return false
	}
	shareLimiter.hits[key] = append(kept, now)
	if len(shareLimiter.hits) > 5000 { // keep the map small
		for k, v := range shareLimiter.hits {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > time.Minute {
				delete(shareLimiter.hits, k)
			}
		}
	}
	return true
}

func clientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	return r.RemoteAddr
}

type pageLine struct {
	Name   string
	Extra  []string
	Qty    string
	Amount string
}

type pagePay struct{ Method, Amount string }

type billPage struct {
	Outlet, Address, Phone, GSTIN, FSSAI    string
	Title, InvoiceNo, When, Where           string
	Lines                                   []pageLine
	Subtotal, Discount, Loyalty, Service    string
	CGST, SGST, Half, RoundOff, Total       string
	Tax                                     bool
	Paid                                    bool
	Pays                                    []pagePay
	Customer                                string
	PointsEarned, PointsBalance, PointsUsed int64
}

func inr(p int64) string {
	neg := p < 0
	if neg {
		p = -p
	}
	whole, frac := p/100, p%100
	s := fmt.Sprintf("%d", whole)
	if len(s) > 3 { // Indian grouping: 12,34,567
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	out := fmt.Sprintf("₹%s.%02d", s, frac)
	if neg {
		return "-" + out
	}
	return out
}

func grams(g int) string {
	if g >= 1000 {
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", float64(g)/1000), "0"), ".") + " kg"
	}
	return fmt.Sprintf("%d g", g)
}

// PublicBill shows a shared bill. Anyone with the link can read it, nobody can change anything.
func (h *Handler) PublicBill(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !shareAllowed(clientIP(r)) {
		http.Error(w, "Too many requests. Please try again in a minute.", http.StatusTooManyRequests)
		return
	}
	token := chi.URLParam(r, "token")
	if len(token) < 20 || len(token) > 40 {
		http.NotFound(w, r)
		return
	}
	var billID, outletID string
	err := h.DB.QueryRow(r.Context(), `SELECT id::text, outlet_id::text FROM pos.bills WHERE share_token=$1 AND status <> 'void' AND deleted_at IS NULL`, token).Scan(&billID, &outletID)
	if err == pgx.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	bd, err := billDetail(r.Context(), h.DB, outletID, billID)
	if err != nil {
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	b := bd.Bill
	p := billPage{
		Outlet: bd.Outlet.Name, Address: strings.Trim(strings.Join([]string{bd.Outlet.Address, bd.Outlet.City}, ", "), ", "),
		Phone: bd.Outlet.Phone, FSSAI: bd.Outlet.FSSAI,
		InvoiceNo: b.InvoiceNo, Tax: b.DocumentType == "tax_invoice", Paid: b.Status == "paid",
		When: func() string {
			t := b.CreatedAt
			if b.PaidAt != nil {
				t = *b.PaidAt
			}
			return t.In(ist).Format("02 Jan 2006, 3:04 PM")
		}(),
		Subtotal: inr(b.Subtotal), Total: inr(b.GrandTotal), Half: fmt.Sprintf("%g", float64(b.GSTRateBP)/200),
		CGST: inr(b.CGST), SGST: inr(b.SGST),
	}
	if p.Tax {
		p.Title, p.GSTIN = "TAX INVOICE", bd.Outlet.GSTIN
	} else {
		p.Title = "BILL OF SUPPLY"
	}
	p.Where = map[string]string{"dine_in": "Dine In", "takeaway": "Takeaway", "delivery": "Delivery"}[bd.OrderType]
	if bd.TableName != "" {
		p.Where += " · Table " + bd.TableName
	}
	if b.DiscountAmount > 0 {
		p.Discount = inr(-b.DiscountAmount)
	}
	if b.LoyaltyAmount > 0 {
		p.Loyalty, p.PointsUsed = inr(-b.LoyaltyAmount), b.LoyaltyPoints
	}
	if b.ServiceCharge > 0 {
		p.Service = inr(b.ServiceCharge)
	}
	if b.RoundOff != 0 {
		p.RoundOff = inr(b.RoundOff)
	}
	for _, l := range bd.Lines {
		pl := pageLine{Name: l.Name, Qty: fmt.Sprintf("%d", l.Qty), Amount: inr(l.UnitPrice * int64(l.Qty))}
		if l.WeightG != nil {
			pl.Qty = grams(*l.WeightG)
		}
		if l.VariantName != "" {
			pl.Extra = append(pl.Extra, l.VariantName)
		}
		for _, m := range l.Modifiers {
			pl.Extra = append(pl.Extra, "+ "+m.Name)
		}
		p.Lines = append(p.Lines, pl)
	}
	for _, py := range b.Payments {
		p.Pays = append(p.Pays, pagePay{Method: map[string]string{"cash": "Cash", "upi": "UPI", "card": "Card", "other": "Other"}[py.Method], Amount: inr(py.Amount)})
	}
	if bd.Customer != nil {
		p.Customer = strings.TrimSpace(bd.Customer.Name)
		if bd.Customer.IsMember {
			p.PointsEarned, p.PointsBalance = bd.Customer.PointsEarned, bd.Customer.Points
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = billTemplate.Execute(w, p)
}

// The page uses no colour codes: it follows the reader's own light / dark setting.
var billTemplate = template.Must(template.New("bill").Parse(`<!doctype html>
<html lang="en"><head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex,nofollow"><meta name="color-scheme" content="light dark">
<title>Bill {{.InvoiceNo}}</title>
<style>
  body { font-family: "Courier New", ui-monospace, monospace; font-size: 14px; line-height: 1.4; margin: 0; padding: 16px; }
  .bill { max-width: 380px; margin: 0 auto; }
  .c { text-align: center } .b { font-weight: 700 } .s { font-size: 12px } .big { font-size: 18px }
  .row { display: flex; justify-content: space-between; gap: 12px }
  .item { display: grid; grid-template-columns: 1fr auto auto; gap: 8px }
  .item .q { min-width: 44px; text-align: center } .item .a { min-width: 84px; text-align: right }
  .x { padding-left: 12px; font-size: 12px; opacity: .8 }
  hr { border: 0; border-top: 1px dashed currentColor; margin: 10px 0; opacity: .7 }
  hr.solid { border-top-style: solid }
  button { font: inherit; padding: 10px 16px; margin-top: 16px; width: 100%; border: 1px solid currentColor; background: none; color: inherit; border-radius: 8px; cursor: pointer }
  @media print { button { display: none } }
</style></head><body><div class="bill">
<div class="c b big">{{.Outlet}}</div>
{{if .Address}}<div class="c s">{{.Address}}</div>{{end}}
{{if .Phone}}<div class="c s">Ph: {{.Phone}}</div>{{end}}
{{if .GSTIN}}<div class="c s">GSTIN: {{.GSTIN}}</div>{{end}}
{{if .FSSAI}}<div class="c s">FSSAI: {{.FSSAI}}</div>{{end}}
<div class="c b" style="margin-top:8px">{{.Title}}</div>
<hr>
<div class="row s"><span>No: {{.InvoiceNo}}</span><span>{{.When}}</span></div>
<div class="s">{{.Where}}{{if .Customer}} · {{.Customer}}{{end}}</div>
<hr>
{{range .Lines}}<div class="item"><span>{{.Name}}</span><span class="q">{{.Qty}}</span><span class="a">{{.Amount}}</span></div>
{{range .Extra}}<div class="x">{{.}}</div>{{end}}{{end}}
<hr>
<div class="row"><span>Subtotal</span><span>{{.Subtotal}}</span></div>
{{if .Discount}}<div class="row"><span>Discount</span><span>{{.Discount}}</span></div>{{end}}
{{if .Loyalty}}<div class="row"><span>Loyalty points ({{.PointsUsed}})</span><span>{{.Loyalty}}</span></div>{{end}}
{{if .Service}}<div class="row"><span>Service charge</span><span>{{.Service}}</span></div>{{end}}
{{if .Tax}}<div class="row s"><span>CGST @{{.Half}}%</span><span>{{.CGST}}</span></div>
<div class="row s"><span>SGST @{{.Half}}%</span><span>{{.SGST}}</span></div>{{end}}
{{if .RoundOff}}<div class="row s"><span>Round off</span><span>{{.RoundOff}}</span></div>{{end}}
<hr class="solid">
<div class="row b big"><span>TOTAL</span><span>{{.Total}}</span></div>
<hr class="solid">
{{if .Paid}}<div class="c b">** PAID **</div>
{{range .Pays}}<div class="row s"><span>{{.Method}}</span><span>{{.Amount}}</span></div>{{end}}{{end}}
{{if .PointsEarned}}<div class="c s" style="margin-top:8px">You earned {{.PointsEarned}} points. Balance: {{.PointsBalance}} points.</div>{{end}}
<div class="c s" style="margin-top:8px">Thank you! Visit again.</div>
<button onclick="window.print()">Print or save this bill</button>
</div></body></html>`))
