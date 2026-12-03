package catalog

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// newQRToken is a random, unguessable value printed in the table QR (never the table number).
func newQRToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ======================= areas =======================

type area struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SortOrder  int    `json:"sort_order"`
	TableCount int    `json:"table_count"`
}

func (h *Handler) ListAreas(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT a.id::text, a.name, a.sort_order,
		       (SELECT count(*) FROM catalog.dining_tables t WHERE t.area_id=a.id AND t.is_active)
		FROM catalog.areas a WHERE a.outlet_id=$1::bigint ORDER BY a.sort_order, a.name`, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []area{}
	for rows.Next() {
		var a area
		if err := rows.Scan(&a.ID, &a.Name, &a.SortOrder, &a.TableCount); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, a)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type areaIn struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

func (in *areaIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 60 {
		httpx.Error(w, http.StatusBadRequest, "area name is required (max 60 characters)")
		return false
	}
	return true
}

func (h *Handler) CreateArea(w http.ResponseWriter, r *http.Request) {
	var in areaIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(),
		`INSERT INTO catalog.areas (outlet_id, name, sort_order) VALUES ($1::bigint,$2,$3) RETURNING id::text`,
		auth.OutletID(r.Context()), in.Name, in.SortOrder).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdateArea(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in areaIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	tag, err := h.DB.Exec(r.Context(),
		`UPDATE catalog.areas SET name=$3, sort_order=$4 WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), in.Name, in.SortOrder)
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

func (h *Handler) DeleteArea(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var n int
	if err := h.DB.QueryRow(r.Context(),
		`SELECT count(*) FROM catalog.dining_tables WHERE area_id=$1::bigint AND is_active`, id).Scan(&n); err != nil {
		httpx.Fail(w, err)
		return
	}
	if n > 0 {
		httpx.Error(w, http.StatusConflict, "this area still has tables. Move or delete them first")
		return
	}
	if _, err := h.DB.Exec(r.Context(),
		`DELETE FROM catalog.areas WHERE id=$1::bigint AND outlet_id=$2::bigint`, id, auth.OutletID(r.Context())); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ======================= tables =======================

type table struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Seats    int     `json:"seats"`
	Status   string  `json:"status"`
	AreaID   *string `json:"area_id"`
	AreaName string  `json:"area_name"`
	QRToken  string  `json:"qr_token,omitempty"` // only for users who manage tables
}

func (h *Handler) ListTables(w http.ResponseWriter, r *http.Request) {
	showQR := auth.FromContext(r.Context()).Has("table.manage")
	rows, err := h.DB.Query(r.Context(), `
		SELECT t.id::text, t.name, t.seats, t.status, t.area_id::text, COALESCE(a.name,''), t.qr_token
		FROM catalog.dining_tables t LEFT JOIN catalog.areas a ON a.id=t.area_id
		WHERE t.outlet_id=$1::bigint AND t.is_active
		ORDER BY COALESCE(a.sort_order,9999), COALESCE(a.name,''), length(t.name), t.name`, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []table{}
	for rows.Next() {
		var t table
		if err := rows.Scan(&t.ID, &t.Name, &t.Seats, &t.Status, &t.AreaID, &t.AreaName, &t.QRToken); err != nil {
			httpx.Fail(w, err)
			return
		}
		if !showQR {
			t.QRToken = ""
		}
		out = append(out, t)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type tableIn struct {
	AreaID *string `json:"area_id"`
	Name   string  `json:"name"`
	Seats  int     `json:"seats"`
}

func (in *tableIn) valid(w http.ResponseWriter) bool {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "" || len(in.Name) > 30:
		httpx.Error(w, http.StatusBadRequest, "table name is required (max 30 characters)")
	case in.Seats < 1 || in.Seats > 50:
		httpx.Error(w, http.StatusBadRequest, "seats must be between 1 and 50")
	case in.AreaID != nil && !httpx.IsID(*in.AreaID):
		httpx.Error(w, http.StatusBadRequest, "invalid area")
	default:
		return true
	}
	return false
}

// areaOK makes sure the area belongs to the current outlet.
func (h *Handler) areaOK(r *http.Request, areaID *string) bool {
	if areaID == nil {
		return true
	}
	var ok bool
	err := h.DB.QueryRow(r.Context(),
		`SELECT EXISTS(SELECT 1 FROM catalog.areas WHERE id=$1::bigint AND outlet_id=$2::bigint)`,
		*areaID, auth.OutletID(r.Context())).Scan(&ok)
	return err == nil && ok
}

func (h *Handler) CreateTable(w http.ResponseWriter, r *http.Request) {
	var in tableIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	if !h.areaOK(r, in.AreaID) {
		httpx.Error(w, http.StatusBadRequest, "invalid area")
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO catalog.dining_tables (outlet_id, area_id, name, seats, qr_token)
		VALUES ($1::bigint,$2::bigint,$3,$4,$5) RETURNING id::text`,
		auth.OutletID(r.Context()), in.AreaID, in.Name, in.Seats, newQRToken()).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

// BulkTables creates T1..Tn quickly during first-time setup.
func (h *Handler) BulkTables(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AreaID *string `json:"area_id"`
		Prefix string  `json:"prefix"`
		Count  int     `json:"count"`
		Seats  int     `json:"seats"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Prefix = strings.TrimSpace(in.Prefix)
	if in.Count < 1 || in.Count > 100 || in.Seats < 1 || in.Seats > 50 || len(in.Prefix) > 20 ||
		(in.AreaID != nil && !httpx.IsID(*in.AreaID)) {
		httpx.Error(w, http.StatusBadRequest, "count must be 1-100 and seats 1-50")
		return
	}
	if !h.areaOK(r, in.AreaID) {
		httpx.Error(w, http.StatusBadRequest, "invalid area")
		return
	}
	created := 0
	for n := 1; n <= in.Count; n++ {
		tag, err := h.DB.Exec(r.Context(), `
			INSERT INTO catalog.dining_tables (outlet_id, area_id, name, seats, qr_token)
			VALUES ($1::bigint,$2::bigint,$3,$4,$5) ON CONFLICT (outlet_id, name) DO NOTHING`,
			auth.OutletID(r.Context()), in.AreaID, in.Prefix+strconv.Itoa(n), in.Seats, newQRToken())
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		created += int(tag.RowsAffected())
	}
	httpx.JSON(w, http.StatusCreated, map[string]int{"created": created})
}

func (h *Handler) UpdateTable(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in tableIn
	if !httpx.Decode(w, r, &in) || !in.valid(w) {
		return
	}
	if !h.areaOK(r, in.AreaID) {
		httpx.Error(w, http.StatusBadRequest, "invalid area")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE catalog.dining_tables SET area_id=$3::bigint, name=$4, seats=$5
		WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), in.AreaID, in.Name, in.Seats)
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

// DeleteTable hides the table (old orders keep their reference). Occupied tables cannot be removed.
func (h *Handler) DeleteTable(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE catalog.dining_tables SET is_active=false, name=name || '~' || left(id::text, 6)
		WHERE id=$1::bigint AND outlet_id=$2::bigint AND status='free'`, id, auth.OutletID(r.Context()))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusConflict, "table not found or currently in use")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RegenerateQR invalidates the old printed QR of a table (use when a QR photo leaks).
func (h *Handler) RegenerateQR(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	tok := newQRToken()
	tag, err := h.DB.Exec(r.Context(),
		`UPDATE catalog.dining_tables SET qr_token=$3 WHERE id=$1::bigint AND outlet_id=$2::bigint`,
		id, auth.OutletID(r.Context()), tok)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"qr_token": tok})
}
