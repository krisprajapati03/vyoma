package catalog

import (
	"net/http"
	"strconv"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// ImageURLExpr is the SQL that turns an item row (alias i) into its picture link, or ” when it has none.
// The ?v= part changes when the picture changes, so phones keep the old one cached only until then.
const ImageURLExpr = `COALESCE((SELECT '/api/public/items/' || i.id::text || '/image?v=' || extract(epoch FROM im.updated_at)::bigint::text
	FROM item_images im WHERE im.item_id = i.id), '')`

const maxImageBytes = 600 * 1024

// SetItemImage saves (replaces) the photo of an item. The browser sends it as base64 JSON (the screen already shrank it).
func (h *Handler) SetItemImage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Data []byte `json:"data"` // JSON base64 is decoded for us
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Data) < 100 || len(in.Data) > maxImageBytes {
		httpx.Error(w, http.StatusBadRequest, "the photo must be smaller than 600 KB")
		return
	}
	// the type comes from the bytes themselves, never from what the browser says
	ct := http.DetectContentType(in.Data)
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		httpx.Error(w, http.StatusBadRequest, "use a JPG, PNG or WebP photo")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO item_images (item_id, content_type, data)
		SELECT i.id, $3, $4 FROM items i WHERE i.id=$1::uuid AND i.brand_id::text=$2
		ON CONFLICT (item_id) DO UPDATE SET content_type=EXCLUDED.content_type, data=EXCLUDED.data, updated_at=now()`,
		id, brandID(r), ct, in.Data)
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

func (h *Handler) DeleteItemImage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	if _, err := h.DB.Exec(r.Context(), `
		DELETE FROM item_images WHERE item_id=$1::uuid AND item_id IN (SELECT id FROM items WHERE brand_id::text=$2)`, id, brandID(r)); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PublicItemImage serves a photo to the customer's phone (no login). Only photos of items that are still on the menu.
func (h *Handler) PublicItemImage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var ct string
	var data []byte
	err := h.DB.QueryRow(r.Context(), `
		SELECT im.content_type, im.data FROM item_images im JOIN items i ON i.id=im.item_id
		WHERE im.item_id=$1::uuid AND i.is_active`, id).Scan(&ct, &data)
	if err == pgx.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // the link carries ?v=, which changes with the photo
	_, _ = w.Write(data)
}
