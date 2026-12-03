package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

var leadStages = []string{"new", "demo", "trial", "paid", "lost"}

type lead struct {
	ID           string    `json:"id"`
	BusinessName string    `json:"business_name"`
	ContactName  string    `json:"contact_name"`
	Phone        string    `json:"phone"`
	Email        string    `json:"email"`
	City         string    `json:"city"`
	Stage        string    `json:"stage"`
	Notes        string    `json:"notes"`
	OwnerID      *string   `json:"owner_id"`
	OwnerName    string    `json:"owner_name"`
	BrandID      *string   `json:"brand_id"`
	NoteCount    int       `json:"note_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

const leadSelect = `
	SELECT l.id::text, l.business_name, l.contact_name, l.phone, COALESCE(l.email,''), COALESCE(l.city,''), l.stage,
	       COALESCE(l.notes,''), l.owner_id::text, COALESCE(u.name,''),
	       (SELECT b.id::text FROM core.brands b WHERE b.lead_id=l.id LIMIT 1),
	       (SELECT count(*) FROM crm.lead_notes n WHERE n.lead_id=l.id), l.created_at, l.updated_at
	FROM crm.leads l LEFT JOIN crm.users u ON u.id=l.owner_id`

func scanLead(row interface{ Scan(...any) error }) (lead, error) {
	var l lead
	err := row.Scan(&l.ID, &l.BusinessName, &l.ContactName, &l.Phone, &l.Email, &l.City, &l.Stage, &l.Notes,
		&l.OwnerID, &l.OwnerName, &l.BrandID, &l.NoteCount, &l.CreatedAt, &l.UpdatedAt)
	return l, err
}

func (h *Handler) ListLeads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	search := clean(q.Get("q"))
	stage := q.Get("stage")
	owner := q.Get("owner_id")
	if owner == "me" {
		owner = actorOf(r).ID
	}
	if owner != "" && owner != "none" && !httpx.IsID(owner) {
		bad(w, "invalid owner")
		return
	}
	limit, offset := pageParams(r, 200, 500)
	rows, err := h.DB.Query(r.Context(), leadSelect+`
		WHERE ($1='' OR l.stage=$1)
		  AND ($2='' OR l.business_name ILIKE $2 OR l.contact_name ILIKE $2 OR l.phone ILIKE $2 OR l.email ILIKE $2 OR l.city ILIKE $2)
		  AND ($3='' OR ($3='none' AND l.owner_id IS NULL) OR l.owner_id::text=$3)
		ORDER BY l.created_at DESC LIMIT $4 OFFSET $5`,
		stage, likeOrEmpty(search), owner, limit, offset)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []lead{}
	for rows.Next() {
		l, err := scanLead(rows)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, l)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func likeOrEmpty(s string) string {
	if s == "" {
		return ""
	}
	return likePattern(s)
}

type leadIn struct {
	BusinessName string  `json:"business_name"`
	ContactName  string  `json:"contact_name"`
	Phone        string  `json:"phone"`
	Email        string  `json:"email"`
	City         string  `json:"city"`
	Stage        string  `json:"stage"`
	Notes        string  `json:"notes"`
	OwnerID      *string `json:"owner_id"`
}

// validate trims and checks; returns an error message or "".
func (in *leadIn) validate() string {
	in.BusinessName, in.ContactName, in.Phone = clean(in.BusinessName), clean(in.ContactName), clean(in.Phone)
	in.Email, in.City, in.Notes = clean(in.Email), clean(in.City), clean(in.Notes)
	switch {
	case in.BusinessName == "" || tooLong(in.BusinessName, 120):
		return "enter the restaurant / business name"
	case in.ContactName == "" || tooLong(in.ContactName, 80):
		return "enter the contact person's name"
	case !phoneRe.MatchString(in.Phone):
		return "enter a valid phone number"
	case in.Email != "" && (!emailRe.MatchString(in.Email) || tooLong(in.Email, 120)):
		return "enter a valid email address"
	case tooLong(in.City, 60):
		return "city is too long"
	case tooLong(in.Notes, 2000):
		return "notes are too long"
	case in.Stage != "" && !oneOf(in.Stage, leadStages...):
		return "unknown stage"
	}
	if in.OwnerID != nil && *in.OwnerID == "" {
		in.OwnerID = nil
	}
	if in.OwnerID != nil && !httpx.IsID(*in.OwnerID) {
		return "invalid owner"
	}
	return ""
}

func (h *Handler) ownerOK(r *http.Request, id *string) bool {
	if id == nil {
		return true
	}
	var ok bool
	err := h.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM crm.users WHERE id=$1::bigint AND is_active)`, *id).Scan(&ok)
	return err == nil && ok
}

func (h *Handler) CreateLead(w http.ResponseWriter, r *http.Request) {
	var in leadIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		bad(w, msg)
		return
	}
	if in.Stage == "" {
		in.Stage = "new"
	}
	if in.OwnerID == nil {
		me := actorOf(r).ID
		in.OwnerID = &me
	}
	if !h.ownerOK(r, in.OwnerID) {
		bad(w, "the chosen owner is not an active CRM user")
		return
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO crm.leads (business_name, contact_name, phone, email, city, stage, notes, owner_id)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,NULLIF($7,''),$8::bigint) RETURNING id::text`,
		in.BusinessName, in.ContactName, in.Phone, in.Email, in.City, in.Stage, in.Notes, in.OwnerID).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "lead.create", "lead", id, map[string]any{"business_name": in.BusinessName, "stage": in.Stage})
	l, err := scanLead(h.DB.QueryRow(r.Context(), leadSelect+` WHERE l.id=$1::bigint`, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, l)
}

type leadNote struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handler) GetLead(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	l, err := scanLead(h.DB.QueryRow(r.Context(), leadSelect+` WHERE l.id=$1::bigint`, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT n.id::text, COALESCE(u.name,'System'), n.body, n.created_at
		FROM crm.lead_notes n LEFT JOIN crm.users u ON u.id=n.author_id
		WHERE n.lead_id=$1::bigint ORDER BY n.created_at DESC`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	notes := []leadNote{}
	for rows.Next() {
		var n leadNote
		if err := rows.Scan(&n.ID, &n.Author, &n.Body, &n.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		notes = append(notes, n)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"lead": l, "notes": notes})
}

func (h *Handler) UpdateLead(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in leadIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		bad(w, msg)
		return
	}
	if !h.ownerOK(r, in.OwnerID) {
		bad(w, "the chosen owner is not an active CRM user")
		return
	}
	var old string
	if err := h.DB.QueryRow(r.Context(), `SELECT stage FROM crm.leads WHERE id=$1::bigint`, id).Scan(&old); err != nil {
		httpx.Fail(w, err)
		return
	}
	stage := in.Stage
	if stage == "" {
		stage = old
	}
	_, err := h.DB.Exec(r.Context(), `
		UPDATE crm.leads SET business_name=$2, contact_name=$3, phone=$4, email=NULLIF($5,''), city=NULLIF($6,''),
		       stage=$7, notes=NULLIF($8,''), owner_id=$9::bigint WHERE id=$1::bigint`,
		id, in.BusinessName, in.ContactName, in.Phone, in.Email, in.City, stage, in.Notes, in.OwnerID)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if stage != old {
		_, _ = h.DB.Exec(r.Context(), `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`,
			id, actorOf(r).ID, "Stage changed: "+old+" to "+stage)
	}
	h.auditNow(r, "lead.update", "lead", id, map[string]any{"business_name": in.BusinessName, "stage": stage})
	l, err := scanLead(h.DB.QueryRow(r.Context(), leadSelect+` WHERE l.id=$1::bigint`, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, l)
}

func (h *Handler) SetLeadStage(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Stage string `json:"stage"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !oneOf(in.Stage, leadStages...) {
		bad(w, "unknown stage")
		return
	}
	var old string
	if err := h.DB.QueryRow(r.Context(), `SELECT stage FROM crm.leads WHERE id=$1::bigint`, id).Scan(&old); err != nil {
		httpx.Fail(w, err)
		return
	}
	if old != in.Stage {
		if _, err := h.DB.Exec(r.Context(), `UPDATE crm.leads SET stage=$2 WHERE id=$1::bigint`, id, in.Stage); err != nil {
			httpx.Fail(w, err)
			return
		}
		_, _ = h.DB.Exec(r.Context(), `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`,
			id, actorOf(r).ID, "Stage changed: "+old+" to "+in.Stage)
		h.auditNow(r, "lead.stage", "lead", id, map[string]any{"from": old, "to": in.Stage})
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"stage": in.Stage})
}

func (h *Handler) AddLeadNote(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Body = clean(in.Body)
	if in.Body == "" || tooLong(in.Body, 2000) {
		bad(w, "write a note (up to 2000 characters)")
		return
	}
	var n leadNote
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)
		RETURNING id::text, body, created_at`,
		id, actorOf(r).ID, in.Body).Scan(&n.ID, &n.Body, &n.CreatedAt)
	n.Author = actorOf(r).Name
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "lead.note", "lead", id, nil)
	httpx.JSON(w, http.StatusCreated, n)
}

func (h *Handler) DeleteLead(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var linked bool
	if err := h.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM core.brands WHERE lead_id=$1::bigint)`, id).Scan(&linked); err != nil {
		httpx.Fail(w, err)
		return
	}
	if linked {
		conflict(w, "this lead was converted to a restaurant and cannot be deleted")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `DELETE FROM crm.leads WHERE id=$1::bigint`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	h.auditNow(r, "lead.delete", "lead", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// leadForward moves the lead linked to a brand forward in the pipeline (never backwards, never out of "lost").
func leadForward(r *http.Request, q querier, brandID, to string) {
	from := []string{"new", "demo"}
	if to == "paid" {
		from = []string{"new", "demo", "trial"}
	}
	_, _ = q.Exec(r.Context(), `UPDATE crm.leads SET stage=$2 WHERE id=(SELECT lead_id FROM core.brands WHERE id=$1::bigint) AND stage = ANY($3)`,
		brandID, to, from)
}

// StaffOptions lists active CRM users (for "assigned to" pickers). Any signed-in CRM user may call it.
func (h *Handler) StaffOptions(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `SELECT id::text, name, role FROM crm.users WHERE is_active ORDER BY name`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []Actor{}
	for rows.Next() {
		var a Actor
		if err := rows.Scan(&a.ID, &a.Name, &a.Role); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, a)
	}
	httpx.JSON(w, http.StatusOK, out)
}
