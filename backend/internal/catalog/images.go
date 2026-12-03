package catalog

import (
	"log"
	"net/http"
	"strconv"

	"github.com/crew/online-pos/backend/internal/cloudinary"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// ImageURLExpr is the SQL that turns an item row (alias i) into its picture link, or ” when it has none.
// A Cloudinary photo has its own address; a photo kept in the database is served by PublicItemImage.
// The ?v= part changes when the picture changes, so phones keep the old one cached only until then.
const ImageURLExpr = `COALESCE((SELECT COALESCE(im.url, '/api/public/items/' || i.id::text || '/image?v=' || extract(epoch FROM im.updated_at)::bigint::text)
	FROM catalog.item_images im WHERE im.item_id = i.id), '')`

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

	var brandName string
	err := h.DB.QueryRow(r.Context(),
		`SELECT b.name FROM catalog.items i JOIN core.brands b ON b.id=i.brand_id WHERE i.id=$1::bigint AND i.brand_id=$2::bigint`, id, brandID(r)).Scan(&brandName)
	if err == pgx.ErrNoRows {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	// Production: the photo goes to Cloudinary, into THIS restaurant's own folder (chosen here, never by the request).
	if cl := cloudinary.FromEnv(); cl != nil {
		up, err := cl.Upload(r.Context(), cloudinary.TenantFolder(brandID(r), brandName), id, in.Data)
		if err != nil {
			log.Printf("photo upload failed: %v", err)
			httpx.Error(w, http.StatusBadGateway, "the photo could not be saved right now. Please try again")
			return
		}
		if _, err := h.DB.Exec(r.Context(), `
			INSERT INTO catalog.item_images (item_id, url, public_id) VALUES ($1::bigint, $2, $3)
			ON CONFLICT (item_id) DO UPDATE SET url=EXCLUDED.url, public_id=EXCLUDED.public_id, data=NULL, content_type=NULL, updated_at=now()`,
			id, up.URL, up.PublicID); err != nil {
			httpx.Fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Local development (no Cloudinary keys): keep the picture in the database.
	if _, err := h.DB.Exec(r.Context(), `
		INSERT INTO catalog.item_images (item_id, content_type, data) VALUES ($1::bigint, $2, $3)
		ON CONFLICT (item_id) DO UPDATE SET content_type=EXCLUDED.content_type, data=EXCLUDED.data, url=NULL, public_id=NULL, updated_at=now()`,
		id, ct, in.Data); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) DeleteItemImage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var publicID *string
	err := h.DB.QueryRow(r.Context(), `
		DELETE FROM catalog.item_images WHERE item_id=$1::bigint AND item_id IN (SELECT id FROM catalog.items WHERE brand_id=$2::bigint) RETURNING public_id`,
		id, brandID(r)).Scan(&publicID)
	if err != nil && err != pgx.ErrNoRows {
		httpx.Fail(w, err)
		return
	}
	if publicID != nil {
		if cl := cloudinary.FromEnv(); cl != nil {
			if err := cl.Destroy(r.Context(), *publicID); err != nil {
				log.Printf("photo delete on cloudinary failed: %v", err) // it no longer shows on the menu; the file can be cleaned later
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// PublicItemImage serves a photo kept in the database (no Cloudinary) to the customer's phone, no login.
// Only photos of items that are still on the menu.
func (h *Handler) PublicItemImage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var ct string
	var data []byte
	err := h.DB.QueryRow(r.Context(), `
		SELECT im.content_type, im.data FROM catalog.item_images im JOIN catalog.items i ON i.id=im.item_id
		WHERE im.item_id=$1::bigint AND i.is_active AND im.data IS NOT NULL`, id).Scan(&ct, &data)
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
