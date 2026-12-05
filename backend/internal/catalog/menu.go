// Package catalog holds everything the restaurant sets up first:
// categories, items, areas/tables and outlet settings.
package catalog

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	DB *pgxpool.Pool
	IP *auth.IPAccess // set with WithIP; used to refresh the network-lock cache
}

func New(db *pgxpool.Pool) *Handler { return &Handler{DB: db} }

func brandID(r *http.Request) string { return auth.FromContext(r.Context()).BrandID }

// ======================= categories (brand-wide) =======================

type category struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	IsActive  bool   `json:"is_active"`
	ItemCount int    `json:"item_count"`
}

func (h *Handler) ListCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT c.id::text, c.name, c.sort_order, c.is_active,
		       (SELECT count(*) FROM catalog.items i WHERE i.category_id=c.id AND i.is_active)
		FROM catalog.categories c WHERE c.brand_id=$1::bigint AND c.is_active ORDER BY c.sort_order, c.name`, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []category{}
	for rows.Next() {
		var c category
		if err := rows.Scan(&c.ID, &c.Name, &c.SortOrder, &c.IsActive, &c.ItemCount); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, c)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type categoryIn struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	IsActive  *bool  `json:"is_active"`
}

func (in *categoryIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		httpx.Error(w, http.StatusBadRequest, "category name is required (max 80 characters)")
		return false
	}
	return true
}

func (h *Handler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(),
		`INSERT INTO catalog.categories (brand_id, name, sort_order) VALUES ($1::bigint,$2,$3) RETURNING id::text`,
		brandID(r), in.Name, in.SortOrder).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in categoryIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	tag, err := h.DB.Exec(r.Context(),
		`UPDATE catalog.categories SET name=$3, sort_order=$4, is_active=$5 WHERE id=$1::bigint AND brand_id=$2::bigint`,
		id, brandID(r), in.Name, in.SortOrder, active)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var n int
	if err := h.DB.QueryRow(r.Context(),
		`SELECT count(*) FROM catalog.items WHERE category_id=$1::bigint AND is_active`, id).Scan(&n); err != nil {
		httpx.Fail(w, err)
		return
	}
	if n > 0 {
		httpx.Error(w, http.StatusConflict, "this category still has items. Move or delete them first")
		return
	}
	// items that were soft-deleted still point here, so hide the category instead of removing it
	tag, err := h.DB.Exec(r.Context(),
		`UPDATE catalog.categories SET is_active=false WHERE id=$1::bigint AND brand_id=$2::bigint`, id, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ======================= items (brand-wide, price override per outlet) =======================

type item struct {
	ID           string `json:"id"`
	CategoryID   string `json:"category_id"`
	CategoryName string `json:"category_name"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	FoodType     string `json:"food_type"`
	Price        int64  `json:"price"`        // brand base price, paise
	OutletPrice  *int64 `json:"outlet_price"` // override for the current outlet, paise
	IsAvailable  bool   `json:"is_available"` // for the current outlet
	OutsideGST   bool   `json:"outside_gst"`
	SortOrder    int    `json:"sort_order"`
	SoldBy       string `json:"sold_by"`
	IsActive     bool   `json:"is_active"`
	VariantCount int    `json:"variant_count"`
	Image        string `json:"image"` // photo link for the customer QR menu, "" = none
	GroupCount   int    `json:"group_count"`
	Barcode      string `json:"barcode"` // kirana shops only, "" = none
}

func (h *Handler) ListItems(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT i.id::text, i.category_id::text, c.name, i.name, COALESCE(i.description,''), i.food_type,
		       i.price, oi.price, COALESCE(oi.is_available,true), i.outside_gst, i.sort_order, i.is_active, i.sold_by,
		       (SELECT count(*) FROM catalog.item_variants v WHERE v.item_id=i.id AND v.is_active),
		       (SELECT count(*) FROM catalog.item_modifier_groups x WHERE x.item_id=i.id),
		       ''||`+ImageURLExpr+`, COALESCE(i.barcode,'')
		FROM catalog.items i
		JOIN catalog.categories c ON c.id=i.category_id
		LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$2::bigint
		WHERE i.brand_id=$1::bigint AND i.is_active
		ORDER BY c.sort_order, c.name, i.sort_order, i.name`, brandID(r), auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.CategoryID, &it.CategoryName, &it.Name, &it.Description, &it.FoodType,
			&it.Price, &it.OutletPrice, &it.IsAvailable, &it.OutsideGST, &it.SortOrder, &it.IsActive, &it.SoldBy, &it.VariantCount, &it.GroupCount, &it.Image, &it.Barcode); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, it)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type itemIn struct {
	CategoryID  string `json:"category_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	FoodType    string `json:"food_type"`
	Price       int64  `json:"price"` // paise
	OutsideGST  bool   `json:"outside_gst"`
	SortOrder   int    `json:"sort_order"`
	SoldBy      string `json:"sold_by"` // unit | weight (price is then per 1 Kg)
	Barcode     string `json:"barcode"` // optional, only for a kirana shop whose plan has barcode scanning
}

var barcodeRe = regexp.MustCompile(`^[A-Za-z0-9._-]{4,40}$`)

// checkBarcode refuses a barcode when the brand is not a kirana shop with the barcode plan, or when another live
// item already uses it. It answers the client itself and returns false in those cases.
func (h *Handler) checkBarcode(w http.ResponseWriter, r *http.Request, in *itemIn, itemID string) bool {
	if in.Barcode == "" {
		return true
	}
	if !auth.BarcodeOn(r.Context(), h.DB, brandID(r)) {
		httpx.Error(w, http.StatusForbidden, "barcode scanning is not included in your plan. Contact support to upgrade")
		return false
	}
	var other string
	err := h.DB.QueryRow(r.Context(), `
		SELECT name FROM catalog.items WHERE brand_id=$1::bigint AND barcode=$2 AND is_active AND id<>COALESCE(NULLIF($3,'')::bigint,0) LIMIT 1`,
		brandID(r), in.Barcode, itemID).Scan(&other)
	if err == nil {
		httpx.Error(w, http.StatusConflict, "this barcode is already used by "+other)
		return false
	}
	return true
}

func (in *itemIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Barcode = strings.TrimSpace(in.Barcode)
	if in.SoldBy == "" {
		in.SoldBy = "unit"
	}
	switch {
	case !httpx.IsID(in.CategoryID):
		httpx.Error(w, http.StatusBadRequest, "choose a category")
	case in.Name == "" || len(in.Name) > 120:
		httpx.Error(w, http.StatusBadRequest, "item name is required (max 120 characters)")
	case in.Price < 0 || in.Price > 10_000_000:
		httpx.Error(w, http.StatusBadRequest, "price must be between 0 and 1,00,000 rupees")
	case in.FoodType != "veg" && in.FoodType != "non_veg" && in.FoodType != "egg" && in.FoodType != "none":
		httpx.Error(w, http.StatusBadRequest, "invalid food type")
	case in.SoldBy != "unit" && in.SoldBy != "weight":
		httpx.Error(w, http.StatusBadRequest, "sold by must be unit or weight")
	case len(in.Description) > 500:
		httpx.Error(w, http.StatusBadRequest, "description is too long")
	case in.Barcode != "" && !barcodeRe.MatchString(in.Barcode):
		httpx.Error(w, http.StatusBadRequest, "barcode must be 4 to 40 letters, digits or - . _ (no spaces)")
	default:
		return true
	}
	return false
}

func (h *Handler) categoryInBrand(r *http.Request, categoryID string) (bool, error) {
	var ok bool
	err := h.DB.QueryRow(r.Context(),
		`SELECT EXISTS(SELECT 1 FROM catalog.categories WHERE id=$1::bigint AND brand_id=$2::bigint AND is_active)`,
		categoryID, brandID(r)).Scan(&ok)
	return ok, err
}

func (h *Handler) CreateItem(w http.ResponseWriter, r *http.Request) {
	var in itemIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	if ok, err := h.categoryInBrand(r, in.CategoryID); err != nil || !ok {
		httpx.Error(w, http.StatusBadRequest, "choose a valid category")
		return
	}
	if !h.checkBarcode(w, r, &in, "") {
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO catalog.items (brand_id, category_id, name, description, food_type, price, outside_gst, sort_order, sold_by, barcode)
		VALUES ($1::bigint,$2::bigint,$3,NULLIF($4,''),$5,$6,$7,$8,$9,NULLIF($10,'')) RETURNING id::text`,
		brandID(r), in.CategoryID, in.Name, in.Description, in.FoodType, in.Price, in.OutsideGST, in.SortOrder, in.SoldBy, in.Barcode).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in itemIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	if ok, err := h.categoryInBrand(r, in.CategoryID); err != nil || !ok {
		httpx.Error(w, http.StatusBadRequest, "choose a valid category")
		return
	}
	if !h.checkBarcode(w, r, &in, id) {
		return
	}
	// With no barcode permission the field is left as it is (COALESCE of the old value), so a plan downgrade
	// or an edit from a screen without the field never wipes the stored barcodes.
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE catalog.items SET category_id=$3::bigint, name=$4, description=NULLIF($5,''), food_type=$6,
		       price=$7, outside_gst=$8, sort_order=$9, sold_by=$10,
		       barcode=CASE WHEN $12 THEN NULLIF($11,'') ELSE barcode END
		WHERE id=$1::bigint AND brand_id=$2::bigint`,
		id, brandID(r), in.CategoryID, in.Name, in.Description, in.FoodType, in.Price, in.OutsideGST, in.SortOrder, in.SoldBy,
		in.Barcode, auth.BarcodeOn(r.Context(), h.DB, brandID(r)))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteItem never removes the row: old bills still refer to it. It is hidden everywhere instead.
func (h *Handler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	tag, err := h.DB.Exec(r.Context(),
		`UPDATE catalog.items SET is_active=false WHERE id=$1::bigint AND brand_id=$2::bigint`, id, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetOutletItem sets this outlet's own price and availability for an item (franchise friendly).
func (h *Handler) SetOutletItem(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Price       *int64 `json:"price"` // null = use brand price
		IsAvailable bool   `json:"is_available"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Price != nil && (*in.Price < 0 || *in.Price > 10_000_000) {
		httpx.Error(w, http.StatusBadRequest, "invalid price")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO catalog.outlet_items (outlet_id, item_id, price, is_available)
		SELECT $3::bigint, i.id, $4, $5 FROM catalog.items i WHERE i.id=$1::bigint AND i.brand_id=$2::bigint
		ON CONFLICT (outlet_id, item_id) DO UPDATE SET price=EXCLUDED.price, is_available=EXCLUDED.is_available`,
		id, brandID(r), auth.OutletID(r.Context()), in.Price, in.IsAvailable)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ======================= menu for POS / waiter =======================

type menuItem struct {
	ID         string `json:"id"`
	CategoryID string `json:"category_id"`
	Name       string `json:"name"`
	FoodType   string `json:"food_type"`
	Price      int64  `json:"price"` // effective price for this outlet
	Available  bool   `json:"available"`
	OutsideGST bool   `json:"outside_gst"`
	SoldBy     string `json:"sold_by"`
	// sizes (Half / Full): when there are some, the cashier MUST pick one; each carries its full price
	Variants []variantView `json:"variants"`
	// ids of the add-on groups of this item (the groups themselves are listed once, in "modifier_groups")
	GroupIDs []string `json:"group_ids"`
	Barcode  string   `json:"barcode"` // only sent when this brand may scan barcodes
}

// MenuOptions loads sizes and add-ons for the whole brand once (shared by the staff menu and the QR menu).
func MenuOptions(ctx context.Context, db *pgxpool.Pool, brand string) (map[string][]variantView, map[string][]string, []groupView, error) {
	variants := map[string][]variantView{}
	vrows, err := db.Query(ctx, `
		SELECT v.item_id::text, v.id::text, v.name, v.price, v.sort_order FROM catalog.item_variants v
		JOIN catalog.items i ON i.id=v.item_id WHERE i.brand_id=$1::bigint AND i.is_active AND v.is_active
		ORDER BY v.sort_order, v.price, v.name`, brand)
	if err != nil {
		return nil, nil, nil, err
	}
	for vrows.Next() {
		var item string
		var v variantView
		if err := vrows.Scan(&item, &v.ID, &v.Name, &v.Price, &v.SortOrder); err != nil {
			vrows.Close()
			return nil, nil, nil, err
		}
		variants[item] = append(variants[item], v)
	}
	vrows.Close()

	links := map[string][]string{}
	lrows, err := db.Query(ctx, `
		SELECT x.item_id::text, x.group_id::text FROM catalog.item_modifier_groups x
		JOIN catalog.items i ON i.id=x.item_id WHERE i.brand_id=$1::bigint AND i.is_active`, brand)
	if err != nil {
		return nil, nil, nil, err
	}
	for lrows.Next() {
		var item, g string
		if err := lrows.Scan(&item, &g); err != nil {
			lrows.Close()
			return nil, nil, nil, err
		}
		links[item] = append(links[item], g)
	}
	lrows.Close()

	groups := []groupView{}
	idx := map[string]int{}
	grows, err := db.Query(ctx, `SELECT id::text, name, min_select, max_select FROM catalog.modifier_groups WHERE brand_id=$1::bigint ORDER BY sort_order, name`, brand)
	if err != nil {
		return nil, nil, nil, err
	}
	for grows.Next() {
		var g groupView
		if err := grows.Scan(&g.ID, &g.Name, &g.MinSelect, &g.MaxSelect); err != nil {
			grows.Close()
			return nil, nil, nil, err
		}
		g.Modifiers = []modifierView{}
		idx[g.ID] = len(groups)
		groups = append(groups, g)
	}
	grows.Close()
	mrows, err := db.Query(ctx, `
		SELECT m.group_id::text, m.id::text, m.name, m.price FROM catalog.modifiers m JOIN catalog.modifier_groups g ON g.id=m.group_id
		WHERE g.brand_id=$1::bigint AND m.is_active ORDER BY m.sort_order, m.name`, brand)
	if err != nil {
		return nil, nil, nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var gid string
		var m modifierView
		if err := mrows.Scan(&gid, &m.ID, &m.Name, &m.Price); err != nil {
			return nil, nil, nil, err
		}
		if i, ok := idx[gid]; ok {
			groups[i].Modifiers = append(groups[i].Modifiers, m)
		}
	}
	return variants, links, groups, mrows.Err()
}

// Menu returns only what can be sold right now: active categories and items with outlet prices applied.
func (h *Handler) Menu(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cats := []category{}
	crow, err := h.DB.Query(ctx, `
		SELECT c.id::text, c.name, c.sort_order, true, 0 FROM catalog.categories c
		WHERE c.brand_id=$1::bigint AND c.is_active
		  AND EXISTS (SELECT 1 FROM catalog.items i WHERE i.category_id=c.id AND i.is_active)
		ORDER BY c.sort_order, c.name`, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for crow.Next() {
		var c category
		if err := crow.Scan(&c.ID, &c.Name, &c.SortOrder, &c.IsActive, &c.ItemCount); err != nil {
			crow.Close()
			httpx.Fail(w, err)
			return
		}
		cats = append(cats, c)
	}
	crow.Close()

	items := []menuItem{}
	irow, err := h.DB.Query(ctx, `
		SELECT i.id::text, i.category_id::text, i.name, i.food_type,
		       COALESCE(oi.price, i.price), COALESCE(oi.is_available,true), i.outside_gst, i.sold_by, COALESCE(i.barcode,'')
		FROM catalog.items i
		JOIN catalog.categories c ON c.id=i.category_id AND c.is_active
		LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$2::bigint
		WHERE i.brand_id=$1::bigint AND i.is_active
		ORDER BY i.sort_order, i.name`, brandID(r), auth.OutletID(ctx))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer irow.Close()
	for irow.Next() {
		var it menuItem
		if err := irow.Scan(&it.ID, &it.CategoryID, &it.Name, &it.FoodType, &it.Price, &it.Available, &it.OutsideGST, &it.SoldBy, &it.Barcode); err != nil {
			httpx.Fail(w, err)
			return
		}
		items = append(items, it)
	}
	irow.Close()

	variants, links, groups, err := MenuOptions(ctx, h.DB, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	scan := auth.BarcodeOn(ctx, h.DB, brandID(r))
	used := map[string]bool{}
	for i := range items {
		if !scan {
			items[i].Barcode = ""
		}
		items[i].Variants = variants[items[i].ID]
		if items[i].Variants == nil {
			items[i].Variants = []variantView{}
		}
		items[i].GroupIDs = links[items[i].ID]
		if items[i].GroupIDs == nil {
			items[i].GroupIDs = []string{}
		}
		for _, g := range items[i].GroupIDs {
			used[g] = true
		}
	}
	sent := []groupView{}
	for _, g := range groups {
		if used[g.ID] && len(g.Modifiers) > 0 {
			sent = append(sent, g)
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"categories": cats, "items": items, "modifier_groups": sent})
}
