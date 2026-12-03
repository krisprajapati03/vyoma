package catalog

import (
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// Variants (Half / Full, Small / Large) belong to ONE item and carry the full price of that size.
// Add-on groups ("Extra toppings", "Spice level") are brand-wide, hold options with a price, and are attached to items.

// ======================= variants + attached groups of one item =======================

type variantView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Price     int64  `json:"price"` // full price of this size, paise
	SortOrder int    `json:"sort_order"`
}

type itemOptions struct {
	Variants []variantView `json:"variants"`
	GroupIDs []string      `json:"group_ids"`
}

func (h *Handler) ownsItem(r *http.Request, id string) (bool, error) {
	var ok bool
	err := h.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM catalog.items WHERE id=$1::bigint AND brand_id=$2::bigint)`, id, brandID(r)).Scan(&ok)
	return ok, err
}

// GetItemOptions returns the variants and the attached add-on groups of an item (menu.manage).
func (h *Handler) GetItemOptions(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	if ok, err := h.ownsItem(r, id); err != nil || !ok {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	out := itemOptions{Variants: []variantView{}, GroupIDs: []string{}}
	rows, err := h.DB.Query(r.Context(),
		`SELECT id::text, name, price, sort_order FROM catalog.item_variants WHERE item_id=$1::bigint AND is_active ORDER BY sort_order, price, name`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var v variantView
		if err := rows.Scan(&v.ID, &v.Name, &v.Price, &v.SortOrder); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		out.Variants = append(out.Variants, v)
	}
	rows.Close()
	grows, err := h.DB.Query(r.Context(), `SELECT group_id::text FROM catalog.item_modifier_groups WHERE item_id=$1::bigint`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer grows.Close()
	for grows.Next() {
		var g string
		if err := grows.Scan(&g); err != nil {
			httpx.Fail(w, err)
			return
		}
		out.GroupIDs = append(out.GroupIDs, g)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type itemOptionsIn struct {
	Variants []struct {
		ID    string `json:"id"` // empty = new
		Name  string `json:"name"`
		Price int64  `json:"price"`
	} `json:"variants"`
	GroupIDs []string `json:"group_ids"`
}

// SetItemOptions replaces the variants and attached groups of an item in one transaction.
// Variants keep their id when the owner only renames / re-prices them; removed ones are switched off
// (old orders keep their own name/price snapshot, so nothing on a past bill changes).
func (h *Handler) SetItemOptions(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in itemOptionsIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Variants) > 12 || len(in.GroupIDs) > 12 {
		httpx.Error(w, http.StatusBadRequest, "too many sizes or add-on groups (max 12 each)")
		return
	}
	seen := map[string]bool{}
	for i := range in.Variants {
		v := &in.Variants[i]
		v.Name = strings.TrimSpace(v.Name)
		switch {
		case v.Name == "" || len(v.Name) > 40:
			httpx.Error(w, http.StatusBadRequest, "each size needs a name (max 40 characters)")
			return
		case v.Price < 0 || v.Price > 10_000_000:
			httpx.Error(w, http.StatusBadRequest, "size price must be between 0 and 1,00,000 rupees")
			return
		case v.ID != "" && !httpx.IsID(v.ID):
			httpx.Error(w, http.StatusBadRequest, "invalid size")
			return
		case seen[strings.ToLower(v.Name)]:
			httpx.Error(w, http.StatusBadRequest, "two sizes have the same name: "+v.Name)
			return
		}
		seen[strings.ToLower(v.Name)] = true
	}
	for _, g := range in.GroupIDs {
		if !httpx.IsID(g) {
			httpx.Error(w, http.StatusBadRequest, "invalid add-on group")
			return
		}
	}
	if ok, err := h.ownsItem(r, id); err != nil || !ok {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}

	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())

	keep := []string{}
	for i, v := range in.Variants {
		if v.ID != "" {
			tag, err := tx.Exec(r.Context(),
				`UPDATE catalog.item_variants SET name=$3, price=$4, sort_order=$5, is_active=true WHERE id=$1::bigint AND item_id=$2::bigint`, v.ID, id, v.Name, v.Price, i)
			if err != nil {
				httpx.Fail(w, err)
				return
			}
			if tag.RowsAffected() == 0 {
				httpx.Error(w, http.StatusBadRequest, "a size does not belong to this item")
				return
			}
			keep = append(keep, v.ID)
			continue
		}
		var nid string
		if err := tx.QueryRow(r.Context(),
			`INSERT INTO catalog.item_variants (item_id, name, price, sort_order) VALUES ($1::bigint,$2,$3,$4) RETURNING id::text`, id, v.Name, v.Price, i).Scan(&nid); err != nil {
			httpx.Fail(w, err)
			return
		}
		keep = append(keep, nid)
	}
	if _, err := tx.Exec(r.Context(), `UPDATE catalog.item_variants SET is_active=false WHERE item_id=$1::bigint AND NOT (id::text = ANY($2))`, id, keep); err != nil {
		httpx.Fail(w, err)
		return
	}

	if _, err := tx.Exec(r.Context(), `DELETE FROM catalog.item_modifier_groups WHERE item_id=$1::bigint`, id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if len(in.GroupIDs) > 0 {
		tag, err := tx.Exec(r.Context(), `
			INSERT INTO catalog.item_modifier_groups (item_id, group_id)
			SELECT $1::bigint, g.id FROM catalog.modifier_groups g WHERE g.id::text = ANY($2) AND g.brand_id=$3::bigint
			ON CONFLICT DO NOTHING`, id, in.GroupIDs, brandID(r))
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		if int(tag.RowsAffected()) != len(uniq(in.GroupIDs)) {
			httpx.Error(w, http.StatusBadRequest, "an add-on group was not found")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	c := auth.FromContext(r.Context())
	_, _ = h.DB.Exec(r.Context(), `INSERT INTO core.audit_logs (brand_id, outlet_id, user_id, action, entity, entity_id, meta)
		VALUES ($1::bigint, $2::bigint, $3::bigint, 'item.options', 'item', $4, $5)`,
		c.BrandID, auth.OutletID(r.Context()), c.Subject, id, map[string]any{"variants": len(in.Variants), "groups": len(in.GroupIDs)})
	w.WriteHeader(http.StatusNoContent)
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		k := strings.ToLower(s)
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

// ======================= add-on groups (brand-wide) =======================

type modifierView struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Price int64  `json:"price"` // extra paise per piece
}

type groupView struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	MinSelect int            `json:"min_select"` // 0 = optional
	MaxSelect int            `json:"max_select"`
	ItemCount int            `json:"item_count"`
	Modifiers []modifierView `json:"modifiers"`
}

// ListGroups returns every add-on group of the brand with its options (menu.manage).
func (h *Handler) ListGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT g.id::text, g.name, g.min_select, g.max_select,
		       (SELECT count(*) FROM catalog.item_modifier_groups x JOIN catalog.items i ON i.id=x.item_id AND i.is_active WHERE x.group_id=g.id)
		FROM catalog.modifier_groups g WHERE g.brand_id=$1::bigint ORDER BY g.sort_order, g.name`, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	out := []groupView{}
	idx := map[string]int{}
	for rows.Next() {
		var g groupView
		if err := rows.Scan(&g.ID, &g.Name, &g.MinSelect, &g.MaxSelect, &g.ItemCount); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		g.Modifiers = []modifierView{}
		idx[g.ID] = len(out)
		out = append(out, g)
	}
	rows.Close()
	mrows, err := h.DB.Query(r.Context(), `
		SELECT m.group_id::text, m.id::text, m.name, m.price FROM catalog.modifiers m JOIN catalog.modifier_groups g ON g.id=m.group_id
		WHERE g.brand_id=$1::bigint AND m.is_active ORDER BY m.sort_order, m.name`, brandID(r))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer mrows.Close()
	for mrows.Next() {
		var gid string
		var m modifierView
		if err := mrows.Scan(&gid, &m.ID, &m.Name, &m.Price); err != nil {
			httpx.Fail(w, err)
			return
		}
		if i, ok := idx[gid]; ok {
			out[i].Modifiers = append(out[i].Modifiers, m)
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}

type groupIn struct {
	Name      string `json:"name"`
	MinSelect int    `json:"min_select"`
	MaxSelect int    `json:"max_select"`
	Modifiers []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Price int64  `json:"price"`
	} `json:"modifiers"`
}

func (in *groupIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "" || len(in.Name) > 60:
		httpx.Error(w, http.StatusBadRequest, "group name is required (max 60 characters)")
	case len(in.Modifiers) == 0 || len(in.Modifiers) > 40:
		httpx.Error(w, http.StatusBadRequest, "add between 1 and 40 options")
	case in.MinSelect < 0 || in.MaxSelect < 1 || in.MaxSelect > 40 || in.MinSelect > in.MaxSelect:
		httpx.Error(w, http.StatusBadRequest, "choose at least 0 and at most 1 or more, and the minimum cannot be above the maximum")
	case in.MaxSelect > len(in.Modifiers):
		httpx.Error(w, http.StatusBadRequest, "the most they can choose is more than the number of options")
	case in.MinSelect > len(in.Modifiers):
		httpx.Error(w, http.StatusBadRequest, "the minimum is more than the number of options")
	default:
		seen := map[string]bool{}
		for i := range in.Modifiers {
			m := &in.Modifiers[i]
			m.Name = strings.TrimSpace(m.Name)
			switch {
			case m.Name == "" || len(m.Name) > 50:
				httpx.Error(w, http.StatusBadRequest, "each option needs a name (max 50 characters)")
				return false
			case m.Price < 0 || m.Price > 10_000_000:
				httpx.Error(w, http.StatusBadRequest, "option price must be between 0 and 1,00,000 rupees")
				return false
			case m.ID != "" && !httpx.IsID(m.ID):
				httpx.Error(w, http.StatusBadRequest, "invalid option")
				return false
			case seen[strings.ToLower(m.Name)]:
				httpx.Error(w, http.StatusBadRequest, "two options have the same name: "+m.Name)
				return false
			}
			seen[strings.ToLower(m.Name)] = true
		}
		return true
	}
	return false
}

func (h *Handler) saveModifiers(r *http.Request, tx pgx.Tx, gid string, in *groupIn) (bool, error) {
	keep := []string{}
	for i, m := range in.Modifiers {
		if m.ID != "" {
			tag, err := tx.Exec(r.Context(),
				`UPDATE catalog.modifiers SET name=$3, price=$4, sort_order=$5, is_active=true WHERE id=$1::bigint AND group_id=$2::bigint`, m.ID, gid, m.Name, m.Price, i)
			if err != nil {
				return false, err
			}
			if tag.RowsAffected() == 0 {
				return false, nil
			}
			keep = append(keep, m.ID)
			continue
		}
		var nid string
		if err := tx.QueryRow(r.Context(),
			`INSERT INTO catalog.modifiers (group_id, name, price, sort_order) VALUES ($1::bigint,$2,$3,$4) RETURNING id::text`, gid, m.Name, m.Price, i).Scan(&nid); err != nil {
			return false, err
		}
		keep = append(keep, nid)
	}
	_, err := tx.Exec(r.Context(), `UPDATE catalog.modifiers SET is_active=false WHERE group_id=$1::bigint AND NOT (id::text = ANY($2))`, gid, keep)
	return true, err
}

func (h *Handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	var in groupIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	for _, m := range in.Modifiers {
		if m.ID != "" {
			httpx.Error(w, http.StatusBadRequest, "new options cannot have an id")
			return
		}
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	if err := tx.QueryRow(r.Context(),
		`INSERT INTO catalog.modifier_groups (brand_id, name, min_select, max_select) VALUES ($1::bigint,$2,$3,$4) RETURNING id::text`,
		brandID(r), in.Name, in.MinSelect, in.MaxSelect).Scan(&id); err != nil {
		httpx.Fail(w, err)
		return
	}
	if _, err := h.saveModifiers(r, tx, id, &in); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in groupIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	tx, err := h.DB.Begin(r.Context())
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(),
		`UPDATE catalog.modifier_groups SET name=$3, min_select=$4, max_select=$5 WHERE id=$1::bigint AND brand_id=$2::bigint`,
		id, brandID(r), in.Name, in.MinSelect, in.MaxSelect)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	if ok, err := h.saveModifiers(r, tx, id, &in); err != nil {
		httpx.Fail(w, err)
		return
	} else if !ok {
		httpx.Error(w, http.StatusBadRequest, "an option does not belong to this group")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteGroup removes the group and detaches it from items. Old orders keep their own snapshot.
func (h *Handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `DELETE FROM catalog.modifier_groups WHERE id=$1::bigint AND brand_id=$2::bigint`, id, brandID(r))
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
