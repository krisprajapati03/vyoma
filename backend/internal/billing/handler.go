package billing

import (
	"net/http"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ DB *pgxpool.Pool }

func NewHandler(db *pgxpool.Pool) *Handler { return &Handler{DB: db} }

type previewItem struct {
	ItemID string `json:"item_id"`
	Qty    int    `json:"qty"`
}

type previewRequest struct {
	Items         []previewItem `json:"items"`
	DiscountType  string        `json:"discount_type"`
	DiscountValue int64         `json:"discount_value"`
}

type previewLine struct {
	ItemID    string `json:"item_id"`
	Name      string `json:"name"`
	UnitPrice int64  `json:"unit_price"`
	Qty       int    `json:"qty"`
	Amount    int64  `json:"amount"`
}

type previewResponse struct {
	Lines          []previewLine `json:"lines"`
	GSTRateBP      int           `json:"gst_rate_bp"`
	DocumentType   string        `json:"document_type"`
	Subtotal       int64         `json:"subtotal"`
	DiscountAmount int64         `json:"discount_amount"`
	ServiceCharge  int64         `json:"service_charge"`
	TaxableValue   int64         `json:"taxable_value"`
	CGST           int64         `json:"cgst"`
	SGST           int64         `json:"sgst"`
	NonGSTAmount   int64         `json:"non_gst_amount"`
	RoundOff       int64         `json:"round_off"`
	GrandTotal     int64         `json:"grand_total"`
}

// Preview prices a cart WITHOUT saving it. The browser only sends item ids and quantities;
// prices, availability and tax settings are read from the database, so they cannot be tampered with.
func (h *Handler) Preview(w http.ResponseWriter, r *http.Request) {
	var in previewRequest
	if !httpx.Decode(w, r, &in) {
		return
	}
	c := auth.FromContext(r.Context())
	if len(in.Items) == 0 || len(in.Items) > 200 {
		httpx.Error(w, http.StatusBadRequest, "cart is empty or too large")
		return
	}
	if in.DiscountType != "" && !c.Has("discount.apply") {
		httpx.Error(w, http.StatusForbidden, "you do not have permission to give discounts")
		return
	}

	ids := make([]string, 0, len(in.Items))
	for _, it := range in.Items {
		if !httpx.IsID(it.ItemID) || it.Qty < 1 || it.Qty > 99 {
			httpx.Error(w, http.StatusBadRequest, "invalid item or quantity")
			return
		}
		ids = append(ids, it.ItemID)
	}

	outletID := auth.OutletID(r.Context())
	var set struct {
		taxMode, priceMode string
		rate, sc           int
	}
	if err := h.DB.QueryRow(r.Context(),
		`SELECT tax_mode, price_mode, gst_rate_bp, service_charge_bp FROM core.outlets WHERE id=$1::bigint`, outletID).
		Scan(&set.taxMode, &set.priceMode, &set.rate, &set.sc); err != nil {
		httpx.Fail(w, err)
		return
	}

	type priced struct {
		name       string
		price      int64
		outsideGST bool
		available  bool
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT i.id::text, i.name, COALESCE(oi.price, i.price), i.outside_gst, COALESCE(oi.is_available, true)
		FROM catalog.items i LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$3::bigint
		WHERE i.id::text = ANY($1) AND i.brand_id=$2::bigint AND i.is_active`, ids, c.BrandID, outletID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	byID := map[string]priced{}
	for rows.Next() {
		var id string
		var p priced
		if err := rows.Scan(&id, &p.name, &p.price, &p.outsideGST, &p.available); err != nil {
			httpx.Fail(w, err)
			return
		}
		byID[id] = p
	}

	var lines []Line
	var out []previewLine
	for _, it := range in.Items {
		p, ok := byID[it.ItemID]
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "an item in the cart is no longer on the menu")
			return
		}
		if !p.available {
			httpx.Error(w, http.StatusConflict, p.name+" is sold out")
			return
		}
		amount := p.price * int64(it.Qty)
		lines = append(lines, Line{Amount: amount, OutsideGST: p.outsideGST})
		out = append(out, previewLine{ItemID: it.ItemID, Name: p.name, UnitPrice: p.price, Qty: it.Qty, Amount: amount})
	}

	res, err := Calculate(Input{
		Lines:           lines,
		TaxMode:         TaxMode(set.taxMode),
		GSTRateBP:       set.rate,
		PriceMode:       PriceMode(set.priceMode),
		ServiceChargeBP: set.sc,
		DiscountType:    DiscountType(in.DiscountType),
		DiscountValue:   in.DiscountValue,
	})
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.JSON(w, http.StatusOK, previewResponse{
		Lines: out, GSTRateBP: set.rate, DocumentType: res.DocumentType, Subtotal: res.Subtotal,
		DiscountAmount: res.DiscountAmount, ServiceCharge: res.ServiceCharge, TaxableValue: res.TaxableValue,
		CGST: res.CGST, SGST: res.SGST, NonGSTAmount: res.NonGSTAmount, RoundOff: res.RoundOff, GrandTotal: res.GrandTotal,
	})
}
