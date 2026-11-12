// Package catalog holds everything the restaurant sets up first:
// categories, items, areas/tables and outlet settings.
package catalog

import (
	"net/http"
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
		       (SELECT count(*) FROM items i WHERE i.category_id=c.id AND i.is_active)
		FROM categories c WHERE c.brand_id::text=$1 AND c.is_active ORDER BY c.sort_order, c.name`, brandID(r))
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
		`INSERT INTO categories (brand_id, name, sort_order) VALUES ($1::uuid,$2,$3) RETURNING id::text`,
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
		`UPDATE categories SET name=$3, sort_order=$4, is_active=$5 WHERE id=$1::uuid AND brand_id::text=$2`,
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
		`SELECT count(*) FROM items WHERE category_id=$1::uuid AND is_active`, id).Scan(&n); err != nil {
		httpx.Fail(w, err)
		return
	}
	if n > 0 {
		httpx.Error(w, http.StatusConflict, "this category still has items. Move or delete them first")
		return
	}
	// items that were soft-deleted still point here, so hide the category instead of removing it
	tag, err := h.DB.Exec(r.Context(),
		`UPDATE categories SET is_active=false WHERE id=$1::uuid AND brand_id::text=$2`, id, brandID(r))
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
}

func (h *Handler) ListItems(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT i.id::text, i.category_id::text, c.name, i.name, COALESCE(i.description,''), i.food_type,
		       i.price, oi.price, COALESCE(oi.is_available,true), i.outside_gst, i.sort_order, i.is_active, i.sold_by
		FROM items i
		JOIN categories c ON c.id=i.category_id
		LEFT JOIN outlet_items oi ON oi.item_id=i.id AND oi.outlet_id::text=$2
		WHERE i.brand_id::text=$1 AND i.is_active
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
			&it.Price, &it.OutletPrice, &it.IsAvailable, &it.OutsideGST, &it.SortOrder, &it.IsActive, &it.SoldBy); err != nil {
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
}

func (in *itemIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	if in.SoldBy == "" {
		in.SoldBy = "unit"
	}
	switch {
	case !httpx.IsUUID(in.CategoryID):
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
	default:
		return true
	}
	return false
}

func (h *Handler) categoryInBrand(r *http.Request, categoryID string) (bool, error) {
	var ok bool
	err := h.DB.QueryRow(r.Context(),
		`SELECT EXISTS(SELECT 1 FROM categories WHERE id=$1::uuid AND brand_id::text=$2 AND is_active)`,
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
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO items (brand_id, category_id, name, description, food_type, price, outside_gst, sort_order, sold_by)
		VALUES ($1::uuid,$2::uuid,$3,NULLIF($4,''),$5,$6,$7,$8,$9) RETURNING id::text`,
		brandID(r), in.CategoryID, in.Name, in.Description, in.FoodType, in.Price, in.OutsideGST, in.SortOrder, in.SoldBy).Scan(&id)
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
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE items SET category_id=$3::uuid, name=$4, description=NULLIF($5,''), food_type=$6,
		       price=$7, outside_gst=$8, sort_order=$9, sold_by=$10
		WHERE id=$1::uuid AND brand_id::text=$2`,
		id, brandID(r), in.CategoryID, in.Name, in.Description, in.FoodType, in.Price, in.OutsideGST, in.SortOrder, in.SoldBy)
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
		`UPDATE items SET is_active=false WHERE id=$1::uuid AND brand_id::text=$2`, id, brandID(r))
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
		INSERT INTO outlet_items (outlet_id, item_id, price, is_available)
		SELECT $3::uuid, i.id, $4, $5 FROM items i WHERE i.id=$1::uuid AND i.brand_id::text=$2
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
}

// Menu returns only what can be sold right now: active categories and items with outlet prices applied.
func (h *Handler) Menu(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cats := []category{}
	crow, err := h.DB.Query(ctx, `
		SELECT c.id::text, c.name, c.sort_order, true, 0 FROM categories c
		WHERE c.brand_id::text=$1 AND c.is_active
		  AND EXISTS (SELECT 1 FROM items i WHERE i.category_id=c.id AND i.is_active)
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
		       COALESCE(oi.price, i.price), COALESCE(oi.is_available,true), i.outside_gst, i.sold_by
		FROM items i
		JOIN categories c ON c.id=i.category_id AND c.is_active
		LEFT JOIN outlet_items oi ON oi.item_id=i.id AND oi.outlet_id::text=$2
		WHERE i.brand_id::text=$1 AND i.is_active
		ORDER BY i.sort_order, i.name`, brandID(r), auth.OutletID(ctx))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer irow.Close()
	for irow.Next() {
		var it menuItem
		if err := irow.Scan(&it.ID, &it.CategoryID, &it.Name, &it.FoodType, &it.Price, &it.Available, &it.OutsideGST, &it.SoldBy); err != nil {
			httpx.Fail(w, err)
			return
		}
		items = append(items, it)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"categories": cats, "items": items})
}
