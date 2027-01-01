package catalog

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

type outletBrief struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
	City string `json:"city"`
}

func (h *Handler) myOutlets(r *http.Request) ([]outletBrief, error) {
	c := auth.FromContext(r.Context())
	rows, err := h.DB.Query(r.Context(),
		`SELECT id::text, name, code, COALESCE(city,'') FROM core.outlets WHERE id::text = ANY($1) ORDER BY name`, c.OutletIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []outletBrief{}
	for rows.Next() {
		var o outletBrief
		if err := rows.Scan(&o.ID, &o.Name, &o.Code, &o.City); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Me returns who is logged in with FRESH permissions and the outlets they may work in.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	c := auth.FromContext(r.Context())
	outlets, err := h.myOutlets(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	var name string
	_ = h.DB.QueryRow(r.Context(), `SELECT name FROM core.users WHERE id=$1::bigint`, c.Subject).Scan(&name)
	var quickCancel bool
	businessType := "restaurant"
	_ = h.DB.QueryRow(r.Context(), `SELECT quick_cancel, business_type FROM core.brands WHERE id=$1::bigint`, c.BrandID).Scan(&quickCancel, &businessType)
	feats := auth.FeatureMap(r.Context(), h.DB, c.BrandID, "qr_ordering", "inventory")
	feats[auth.BarcodeFeature] = auth.BarcodeOn(r.Context(), h.DB, c.BrandID)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"quick_cancel":    quickCancel,
		"business_type":   businessType,
		"takeaway_direct": h.takeawayDirect(r),
		"id":              c.Subject, "name": name, "role": c.Role, "brand_id": c.BrandID, "perms": c.Perms, "outlets": outlets,
		"features": feats,
	})
}

func (h *Handler) ListOutlets(w http.ResponseWriter, r *http.Request) {
	outlets, err := h.myOutlets(r)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, outlets)
}

// ======================= outlet profile + GST settings =======================

type outletSettings struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Address         string `json:"address"`
	City            string `json:"city"`
	StateCode       string `json:"state_code"`
	Phone           string `json:"phone"`
	GSTIN           string `json:"gstin"`
	FSSAI           string `json:"fssai"`
	UPIID           string `json:"upi_id"`
	TaxMode         string `json:"tax_mode"`
	GSTRateBP       int    `json:"gst_rate_bp"`
	PriceMode       string `json:"price_mode"`
	ServiceChargeBP int    `json:"service_charge_bp"`
	QREnabled       bool   `json:"qr_enabled"`
	QRAutoAccept    bool   `json:"qr_auto_accept"`
	// Pointers: an older settings screen that does not send them leaves the saved values alone.
	QRAccent       *string `json:"qr_accent"`       // colour of the customer QR menu, #rrggbb
	QRPayFirst     *bool   `json:"qr_pay_first"`    // guests pay before the order goes to the kitchen
	TakeawayDirect bool    `json:"takeaway_direct"` // true: takeaway is billed directly, no KOT to the kitchen
	// Role limit for discounts, basis points of the bill (1000 = 10%). The owner is never limited.
	// Pointers so an older settings screen that does not send them leaves the saved limits alone.
	CashierMaxDiscountBP *int `json:"cashier_max_discount_bp"`
	ManagerMaxDiscountBP *int `json:"manager_max_discount_bp"`
}

// takeawayDirect tells whether the current outlet bills takeaway orders directly (no KOT).
func (h *Handler) takeawayDirect(r *http.Request) bool {
	// /me has no outlet middleware: use the X-Outlet-ID header if the user belongs to it, else their first outlet
	c := auth.FromContext(r.Context())
	outlet := ""
	if want := r.Header.Get("X-Outlet-ID"); want != "" {
		for _, id := range c.OutletIDs {
			if id == want {
				outlet = id
			}
		}
	}
	if outlet == "" && len(c.OutletIDs) > 0 {
		outlet = c.OutletIDs[0]
	}
	var on bool
	_ = h.DB.QueryRow(r.Context(), `SELECT takeaway_direct FROM core.outlets WHERE id=$1::bigint`, outlet).Scan(&on)
	return on
}

func (h *Handler) GetOutlet(w http.ResponseWriter, r *http.Request) {
	var o outletSettings
	err := h.DB.QueryRow(r.Context(), `
		SELECT id::text, name, COALESCE(address,''), COALESCE(city,''), COALESCE(state_code,''), COALESCE(phone,''),
		       COALESCE(gstin,''), COALESCE(fssai,''), COALESCE(upi_id,''),
		       tax_mode, gst_rate_bp, price_mode, service_charge_bp, qr_enabled, qr_auto_accept, takeaway_direct,
		       cashier_max_discount_bp, manager_max_discount_bp, qr_accent, qr_pay_first
		FROM core.outlets WHERE id=$1::bigint`, auth.OutletID(r.Context())).
		Scan(&o.ID, &o.Name, &o.Address, &o.City, &o.StateCode, &o.Phone, &o.GSTIN, &o.FSSAI, &o.UPIID,
			&o.TaxMode, &o.GSTRateBP, &o.PriceMode, &o.ServiceChargeBP, &o.QREnabled, &o.QRAutoAccept, &o.TakeawayDirect,
			&o.CashierMaxDiscountBP, &o.ManagerMaxDiscountBP, &o.QRAccent, &o.QRPayFirst)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, o)
}

var (
	gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	upiRe   = regexp.MustCompile(`^[a-zA-Z0-9.\-_]{2,64}@[a-zA-Z0-9]{2,32}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	fssaiRe = regexp.MustCompile(`^[0-9]{14}$`)
)

func (h *Handler) UpdateOutlet(w http.ResponseWriter, r *http.Request) {
	var in outletSettings
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.GSTIN = strings.ToUpper(strings.TrimSpace(in.GSTIN))
	in.UPIID = strings.TrimSpace(in.UPIID)
	in.FSSAI = strings.TrimSpace(in.FSSAI)
	if in.QRAccent != nil {
		*in.QRAccent = strings.ToLower(strings.TrimSpace(*in.QRAccent))
	}

	var msg string
	switch {
	case in.Name == "" || len(in.Name) > 120:
		msg = "outlet name is required"
	case in.TaxMode != "regular_gst" && in.TaxMode != "composition" && in.TaxMode != "no_tax":
		msg = "invalid tax mode"
	case in.PriceMode != "exclusive" && in.PriceMode != "inclusive":
		msg = "invalid price mode"
	case in.GSTRateBP < 0 || in.GSTRateBP > 2800:
		msg = "GST rate must be between 0% and 28%"
	case in.ServiceChargeBP < 0 || in.ServiceChargeBP > 2000:
		msg = "service charge must be between 0% and 20%"
	case in.TaxMode == "regular_gst" && in.GSTIN != "" && !gstinRe.MatchString(in.GSTIN):
		msg = "GSTIN is not valid (15 characters, for example 27ABCDE1234F1Z5)"
	case in.UPIID != "" && !upiRe.MatchString(in.UPIID):
		msg = "UPI ID is not valid (for example shopname@bank)"
	case in.FSSAI != "" && !fssaiRe.MatchString(in.FSSAI):
		msg = "FSSAI number must be 14 digits"
	case in.QRAccent != nil && !colorRe.MatchString(*in.QRAccent):
		msg = "choose a valid colour for the QR menu"
	case len(in.StateCode) > 2:
		msg = "invalid state code"
	case in.CashierMaxDiscountBP != nil && (*in.CashierMaxDiscountBP < 0 || *in.CashierMaxDiscountBP > 10000),
		in.ManagerMaxDiscountBP != nil && (*in.ManagerMaxDiscountBP < 0 || *in.ManagerMaxDiscountBP > 10000):
		msg = "discount limit must be between 0% and 100%"
	}
	if msg == "" && in.QREnabled && !auth.FeatureOn(r.Context(), h.DB, brandID(r), "qr_ordering") {
		httpx.Error(w, http.StatusForbidden, "QR ordering is not included in your plan. Contact support to upgrade")
		return
	}
	if msg != "" {
		httpx.Error(w, http.StatusBadRequest, msg)
		return
	}
	_, err := h.DB.Exec(r.Context(), `
		UPDATE core.outlets SET name=$2, address=NULLIF($3,''), city=NULLIF($4,''), state_code=NULLIF($5,''), phone=NULLIF($6,''),
		       gstin=NULLIF($7,''), fssai=NULLIF($8,''), upi_id=NULLIF($9,''),
		       tax_mode=$10, gst_rate_bp=$11, price_mode=$12, service_charge_bp=$13, qr_enabled=$14, qr_auto_accept=$15, takeaway_direct=$16,
		       cashier_max_discount_bp=COALESCE($17, cashier_max_discount_bp), manager_max_discount_bp=COALESCE($18, manager_max_discount_bp),
		       qr_accent=COALESCE($19, qr_accent), qr_pay_first=COALESCE($20, qr_pay_first)
		WHERE id=$1::bigint`,
		auth.OutletID(r.Context()), in.Name, in.Address, in.City, in.StateCode, in.Phone,
		in.GSTIN, in.FSSAI, in.UPIID, in.TaxMode, in.GSTRateBP, in.PriceMode, in.ServiceChargeBP, in.QREnabled, in.QRAutoAccept, in.TakeawayDirect,
		in.CashierMaxDiscountBP, in.ManagerMaxDiscountBP, in.QRAccent, in.QRPayFirst)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ======================= first-time setup checklist =======================

// SetupStatus tells the Admin panel what is still missing, and tells POS/waiter
// whether the restaurant is ready to take orders.
func (h *Handler) SetupStatus(w http.ResponseWriter, r *http.Request) {
	var s struct {
		Categories int  `json:"categories"`
		Items      int  `json:"items"`
		Tables     int  `json:"tables"`
		Staff      int  `json:"staff"`
		HasUPI     bool `json:"has_upi"`
		Ready      bool `json:"ready_for_orders"`
		// NeedsTables is false for a kirana shop: it bills at the counter and has no tables.
		NeedsTables bool `json:"needs_tables"`
	}
	businessType := "restaurant"
	_ = h.DB.QueryRow(r.Context(), `SELECT business_type FROM core.brands WHERE id=$1::bigint`, brandID(r)).Scan(&businessType)
	s.NeedsTables = businessType != "kirana"
	err := h.DB.QueryRow(r.Context(), `
		SELECT
		 (SELECT count(*) FROM catalog.categories WHERE brand_id=$1::bigint AND is_active),
		 (SELECT count(*) FROM catalog.items WHERE brand_id=$1::bigint AND is_active),
		 (SELECT count(*) FROM catalog.dining_tables WHERE outlet_id=$2::bigint AND is_active),
		 (SELECT count(*) FROM core.users WHERE brand_id=$1::bigint AND is_active),
		 (SELECT COALESCE(upi_id,'') <> '' FROM core.outlets WHERE id=$2::bigint)`,
		brandID(r), auth.OutletID(r.Context())).
		Scan(&s.Categories, &s.Items, &s.Tables, &s.Staff, &s.HasUPI)
	if err != nil && err != pgx.ErrNoRows {
		httpx.Fail(w, err)
		return
	}
	s.Ready = s.Categories > 0 && s.Items > 0 && (s.Tables > 0 || !s.NeedsTables)
	httpx.JSON(w, http.StatusOK, s)
}
