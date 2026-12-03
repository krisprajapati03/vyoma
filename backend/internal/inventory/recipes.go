package inventory

import (
	"context"
	"net/http"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

type recipeItem struct {
	ItemID      string  `json:"item_id"`
	Name        string  `json:"name"`
	Category    string  `json:"category"`
	Price       int64   `json:"price"` // paise, outlet price if overridden
	Cost        int64   `json:"cost"`  // food cost per portion, paise
	LineCount   int     `json:"line_count"`
	FoodCostPct float64 `json:"food_cost_pct"`
}

// ListRecipes lists every active menu item of the brand with its food cost at this outlet.
func (h *Handler) ListRecipes(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT i.id::text, i.name, c.name, COALESCE(oi.price, i.price),
		       COALESCE(sum(round(l.quantity * m.cost_per_unit)),0)::bigint, count(l.material_id)
		FROM catalog.items i JOIN catalog.categories c ON c.id=i.category_id
		LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$2::bigint
		LEFT JOIN inventory.recipe_lines l ON l.item_id=i.id AND l.outlet_id=$2::bigint
		LEFT JOIN inventory.materials m ON m.id=l.material_id
		WHERE i.brand_id=$1::bigint AND i.is_active
		GROUP BY i.id, c.name, oi.price, c.sort_order
		ORDER BY c.sort_order, c.name, i.sort_order, i.name`, auth.FromContext(r.Context()).BrandID, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []recipeItem{}
	for rows.Next() {
		var it recipeItem
		if err := rows.Scan(&it.ItemID, &it.Name, &it.Category, &it.Price, &it.Cost, &it.LineCount); err != nil {
			httpx.Fail(w, err)
			return
		}
		if it.Price > 0 && it.LineCount > 0 {
			it.FoodCostPct = float64(it.Cost) * 100 / float64(it.Price)
		}
		out = append(out, it)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type recipeLine struct {
	MaterialID   string  `json:"material_id"`
	MaterialName string  `json:"material_name,omitempty"`
	Unit         string  `json:"unit,omitempty"`
	Quantity     float64 `json:"quantity"`
	CostPerUnit  int64   `json:"cost_per_unit,omitempty"`
	LineCost     int64   `json:"line_cost,omitempty"`
}

func (h *Handler) itemInBrand(ctx context.Context, itemID string) (name string, price int64, err error) {
	err = h.DB.QueryRow(ctx, `SELECT i.name, COALESCE(oi.price, i.price) FROM catalog.items i
		LEFT JOIN catalog.outlet_items oi ON oi.item_id=i.id AND oi.outlet_id=$3::bigint
		WHERE i.id=$1::bigint AND i.brand_id=$2::bigint`, itemID, auth.FromContext(ctx).BrandID, auth.OutletID(ctx)).Scan(&name, &price)
	return
}

func (h *Handler) GetRecipe(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "item_id")
	if !ok {
		return
	}
	name, price, err := h.itemInBrand(r.Context(), id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	rows, err := h.DB.Query(r.Context(), `SELECT l.material_id::text, m.name, m.unit, l.quantity::float8, m.cost_per_unit, round(l.quantity*m.cost_per_unit)::bigint
		FROM inventory.recipe_lines l JOIN inventory.materials m ON m.id=l.material_id
		WHERE l.item_id=$1::bigint AND l.outlet_id=$2::bigint ORDER BY m.name`, id, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	lines := []recipeLine{}
	var cost int64
	for rows.Next() {
		var l recipeLine
		if err := rows.Scan(&l.MaterialID, &l.MaterialName, &l.Unit, &l.Quantity, &l.CostPerUnit, &l.LineCost); err != nil {
			httpx.Fail(w, err)
			return
		}
		cost += l.LineCost
		lines = append(lines, l)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"item_id": id, "name": name, "price": price, "cost": cost, "lines": lines})
}

// SetRecipe replaces the recipe of an item at this outlet. An empty list removes the recipe.
func (h *Handler) SetRecipe(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "item_id")
	if !ok {
		return
	}
	var in struct {
		Lines []recipeLine `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Lines) > 50 {
		httpx.Error(w, http.StatusBadRequest, "a recipe can have at most 50 materials")
		return
	}
	seen := map[string]bool{}
	for i := range in.Lines {
		l := &in.Lines[i]
		l.Quantity = r3(l.Quantity)
		switch {
		case !httpx.IsID(l.MaterialID):
			httpx.Error(w, http.StatusBadRequest, "choose a material for every line")
		case !okNum(l.Quantity) || l.Quantity <= 0:
			httpx.Error(w, http.StatusBadRequest, "quantity per portion must be more than zero (up to 3 decimals)")
		case seen[l.MaterialID]:
			httpx.Error(w, http.StatusBadRequest, "each material can be used only once in a recipe")
		default:
			seen[l.MaterialID] = true
			continue
		}
		return
	}
	if _, _, err := h.itemInBrand(r.Context(), id); err != nil {
		httpx.Fail(w, err)
		return
	}
	ctx := r.Context()
	outlet := auth.OutletID(ctx)
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM inventory.recipe_lines WHERE item_id=$1::bigint AND outlet_id=$2::bigint`, id, outlet); err != nil {
		httpx.Fail(w, err)
		return
	}
	for _, l := range in.Lines {
		var n int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM inventory.materials WHERE id=$1::bigint AND outlet_id=$2::bigint AND is_active`, l.MaterialID, outlet).Scan(&n); err != nil {
			httpx.Fail(w, err)
			return
		}
		if n == 0 {
			httpx.Error(w, http.StatusBadRequest, "one of the materials was not found")
			return
		}
		if _, err = tx.Exec(ctx, `INSERT INTO inventory.recipe_lines (outlet_id, item_id, material_id, quantity) VALUES ($1::bigint,$2::bigint,$3::bigint,$4::numeric)`,
			outlet, id, l.MaterialID, l.Quantity); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	audit(ctx, tx, r, "inventory.recipe.set", "item", id, map[string]any{"lines": len(in.Lines)})
	if err = tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeductForOrder subtracts recipe quantities for every active line of a paid order and writes 'sale' movements.
// It runs inside the payment transaction (hooks.AfterPaid). It is idempotent: an order that already has
// 'sale' movements is skipped. Stock may go negative; the ledger shows the negative balance.
func (h *Handler) DeductForOrder(ctx context.Context, tx pgx.Tx, orderID string) error {
	var outlet string
	if err := tx.QueryRow(ctx, `SELECT outlet_id::text FROM pos.orders WHERE id=$1::bigint`, orderID).Scan(&outlet); err != nil {
		return err
	}
	// serialise concurrent deductions of the same order, then check for earlier ones
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "inv-sale:"+orderID); err != nil {
		return err
	}
	var done bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inventory.movements WHERE type='sale' AND ref_id=$1::bigint)`, orderID).Scan(&done); err != nil {
		return err
	}
	if done {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT l.material_id::text, sum(l.quantity * oi.quantity)::float8
		FROM pos.order_items oi JOIN inventory.recipe_lines l ON l.item_id=oi.item_id AND l.outlet_id=$2::bigint
		WHERE oi.order_id=$1::bigint AND oi.status='active'
		GROUP BY l.material_id ORDER BY l.material_id`, orderID, outlet)
	if err != nil {
		return err
	}
	type use struct {
		id  string
		qty float64
	}
	var uses []use
	for rows.Next() {
		var u use
		if err = rows.Scan(&u.id, &u.qty); err != nil {
			rows.Close()
			return err
		}
		uses = append(uses, u)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, u := range uses {
		q := r3(u.qty)
		if q <= 0 {
			continue
		}
		if _, err = move(ctx, tx, outlet, u.id, "sale", -q, "order", orderID, "", ""); err != nil {
			return err
		}
	}
	return nil
}
