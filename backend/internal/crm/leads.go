package crm

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
)

// Pipeline. new -> contacted -> demo -> demo_done are set by the sales team; trial, trial_expired, paid and
// not_renewed follow the restaurant's subscription (see lifecycle.go); lost is a closed lead (with a reason).
var leadStages = []string{"new", "contacted", "demo", "demo_done", "trial", "trial_expired", "paid", "not_renewed", "lost"}

// where a lead came from; "manual" = typed in by our own team
var leadSources = []string{"manual", "website", "whatsapp", "instagram", "facebook", "google", "referral", "walk_in", "cold_call", "event", "other"}

type lead struct {
	ID           string     `json:"id"`
	BusinessName string     `json:"business_name"`
	ContactName  string     `json:"contact_name"`
	Phone        string     `json:"phone"`
	Email        string     `json:"email"`
	City         string     `json:"city"`
	Stage        string     `json:"stage"`
	Notes        string     `json:"notes"`
	OwnerID      *string    `json:"owner_id"`
	OwnerName    string     `json:"owner_name"`
	BrandID      *string    `json:"brand_id"`
	NoteCount    int        `json:"note_count"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	Source       string     `json:"source"`
	UTMSource    string     `json:"utm_source"`
	UTMMedium    string     `json:"utm_medium"`
	UTMCampaign  string     `json:"utm_campaign"`
	IsHot        bool       `json:"is_hot"`
	LostReason   string     `json:"lost_reason"`
	Reenquiries  int        `json:"reenquiry_count"`
	Calls        int        `json:"calls"`
	NextFollowup *time.Time `json:"next_followup"`
	// Duplicate is true on the response of a create whose phone already belonged to a lead (that lead was updated).
	Duplicate bool `json:"duplicate,omitempty"`
}

const leadSelect = `
	SELECT l.id::text, l.business_name, l.contact_name, l.phone, COALESCE(l.email,''), COALESCE(l.city,''), l.stage,
	       COALESCE(l.notes,''), l.owner_id::text, COALESCE(u.name,''),
	       (SELECT b.id::text FROM core.brands b WHERE b.lead_id=l.id LIMIT 1),
	       (SELECT count(*) FROM crm.lead_notes n WHERE n.lead_id=l.id), l.created_at, l.updated_at,
	       l.source, COALESCE(l.utm_source,''), COALESCE(l.utm_medium,''), COALESCE(l.utm_campaign,''), l.is_hot,
	       COALESCE(l.lost_reason,''), l.reenquiry_count,
	       (SELECT count(*) FROM crm.lead_activities a WHERE a.lead_id=l.id AND a.kind='call'),
	       (SELECT min(a.remind_at) FROM crm.lead_activities a WHERE a.lead_id=l.id AND a.remind_at IS NOT NULL AND NOT a.remind_done)
	FROM crm.leads l LEFT JOIN crm.users u ON u.id=l.owner_id`

// leadByID selects one live (not deleted) lead; bind the id as $1.
const leadByID = leadSelect + ` WHERE l.id=$1::bigint AND l.deleted_at IS NULL`

func scanLead(row interface{ Scan(...any) error }) (lead, error) {
	var l lead
	err := row.Scan(&l.ID, &l.BusinessName, &l.ContactName, &l.Phone, &l.Email, &l.City, &l.Stage, &l.Notes,
		&l.OwnerID, &l.OwnerName, &l.BrandID, &l.NoteCount, &l.CreatedAt, &l.UpdatedAt,
		&l.Source, &l.UTMSource, &l.UTMMedium, &l.UTMCampaign, &l.IsHot, &l.LostReason, &l.Reenquiries, &l.Calls, &l.NextFollowup)
	return l, err
}

func (h *Handler) ListLeads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	search := clean(q.Get("q"))
	stage := q.Get("stage")
	source := q.Get("source")
	owner := q.Get("owner_id")
	if owner == "me" {
		owner = actorOf(r).ID
	}
	if owner != "" && owner != "none" && !httpx.IsID(owner) {
		bad(w, "invalid owner")
		return
	}
	if (stage != "" && !oneOf(stage, leadStages...)) || (source != "" && !oneOf(source, leadSources...)) {
		bad(w, "invalid filter")
		return
	}
	limit, offset := pageParams(r, 200, 500)
	rows, err := h.DB.Query(r.Context(), leadSelect+`
		WHERE l.deleted_at IS NULL
		  AND ($1='' OR l.stage=$1)
		  AND ($2='' OR l.business_name ILIKE $2 OR l.contact_name ILIKE $2 OR l.phone ILIKE $2 OR l.email ILIKE $2 OR l.city ILIKE $2)
		  AND ($3='' OR ($3='none' AND l.owner_id IS NULL) OR ($3<>'none' AND l.owner_id=NULLIF($3,'')::bigint))
		  AND ($4='' OR l.source=$4)
		ORDER BY l.created_at DESC LIMIT $5 OFFSET $6`,
		stage, likeOrEmpty(search), owner, source, limit, offset)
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
	Source       string  `json:"source"`
	UTMSource    string  `json:"utm_source"`
	UTMMedium    string  `json:"utm_medium"`
	UTMCampaign  string  `json:"utm_campaign"`
	LostReason   string  `json:"lost_reason"`
}

// validate trims and checks; returns an error message or "".
func (in *leadIn) validate() string {
	in.BusinessName, in.ContactName, in.Phone = clean(in.BusinessName), clean(in.ContactName), clean(in.Phone)
	in.Email, in.City, in.Notes = clean(in.Email), clean(in.City), clean(in.Notes)
	in.UTMSource, in.UTMMedium, in.UTMCampaign, in.LostReason = clean(in.UTMSource), clean(in.UTMMedium), clean(in.UTMCampaign), clean(in.LostReason)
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
	case in.Source != "" && !oneOf(in.Source, leadSources...):
		return "unknown lead source"
	case tooLong(in.UTMSource, 80), tooLong(in.UTMMedium, 80), tooLong(in.UTMCampaign, 120):
		return "campaign fields are too long"
	case tooLong(in.LostReason, 300):
		return "reason is too long"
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

// recordOwner writes the owner-change history row and a timeline line. from/to may be nil (= nobody).
func recordOwner(ctx context.Context, q querier, leadID string, from, to *string, by string) error {
	var byArg any
	if by != "" {
		byArg = by
	}
	if _, err := q.Exec(ctx, `INSERT INTO crm.lead_owner_history (lead_id, from_user, to_user, changed_by) VALUES ($1::bigint,$2::bigint,$3::bigint,$4::bigint)`,
		leadID, from, to, byArg); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `
		INSERT INTO crm.lead_notes (lead_id, author_id, body)
		VALUES ($1::bigint, $4::bigint, 'Owner changed: ' || COALESCE((SELECT name FROM crm.users WHERE id=$2::bigint),'nobody')
		        || ' to ' || COALESCE((SELECT name FROM crm.users WHERE id=$3::bigint),'nobody'))`, leadID, from, to, byArg)
	return err
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// saveNewLead inserts a lead. When a live lead already has the same phone number (normalised), that lead is
// updated instead - a re-enquiry - so one phone never becomes two leads. inbound = the lead came from a website,
// WhatsApp, ad or other channel (the source fields and the hot flag are refreshed on a re-enquiry).
func (h *Handler) saveNewLead(ctx context.Context, in *leadIn, actor string, inbound bool) (id string, created bool, err error) {
	if in.Source == "" {
		in.Source = "manual"
	}
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback(ctx)

	var norm string
	if err = tx.QueryRow(ctx, `SELECT crm.norm_phone($1)`, in.Phone).Scan(&norm); err != nil {
		return "", false, err
	}
	if len(norm) < 7 {
		return "", false, errBadPhone
	}
	// two people saving the same phone at the same moment wait for each other here
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('crm.lead.phone:' || $1))`, norm); err != nil {
		return "", false, err
	}
	var actorArg any
	if actor != "" {
		actorArg = actor
	}

	var existing, oldStage string
	err = tx.QueryRow(ctx, `SELECT id::text, stage FROM crm.leads WHERE phone_norm=$1 AND deleted_at IS NULL ORDER BY id LIMIT 1`, norm).Scan(&existing, &oldStage)
	switch {
	case err == nil:
		_, err = tx.Exec(ctx, `
			UPDATE crm.leads SET reenquiry_count=reenquiry_count+1, last_enquiry_at=now(),
			       email = COALESCE(email, NULLIF($2,'')), city = COALESCE(city, NULLIF($3,'')),
			       is_hot = is_hot OR $4,
			       source = CASE WHEN $4 THEN $5 ELSE source END,
			       utm_source   = CASE WHEN $4 THEN COALESCE(NULLIF($6,''), utm_source) ELSE utm_source END,
			       utm_medium   = CASE WHEN $4 THEN COALESCE(NULLIF($7,''), utm_medium) ELSE utm_medium END,
			       utm_campaign = CASE WHEN $4 THEN COALESCE(NULLIF($8,''), utm_campaign) ELSE utm_campaign END,
			       stage = CASE WHEN stage='lost' THEN 'new' ELSE stage END,
			       lost_reason = CASE WHEN stage='lost' THEN NULL ELSE lost_reason END
			WHERE id=$1::bigint`,
			existing, in.Email, in.City, inbound, in.Source, in.UTMSource, in.UTMMedium, in.UTMCampaign)
		if err != nil {
			return "", false, err
		}
		body := "Re-enquiry from " + in.Source
		if oldStage == "lost" {
			body += " (lead reopened)"
		}
		if in.Notes != "" {
			body += ": " + in.Notes
		}
		if _, err = tx.Exec(ctx, `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`, existing, actorArg, body); err != nil {
			return "", false, err
		}
		if err = audit(ctx, tx, actor, "lead.reenquiry", "lead", existing, map[string]any{"source": in.Source, "reopened": oldStage == "lost"}); err != nil {
			return "", false, err
		}
		return existing, false, tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return "", false, err
	}

	if in.Stage == "" {
		in.Stage = "new"
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO crm.leads (business_name, contact_name, phone, email, city, stage, notes, owner_id, source,
		                       utm_source, utm_medium, utm_campaign, is_hot, last_enquiry_at)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),$6,NULLIF($7,''),$8::bigint,$9,NULLIF($10,''),NULLIF($11,''),NULLIF($12,''),$13,now())
		RETURNING id::text`,
		in.BusinessName, in.ContactName, in.Phone, in.Email, in.City, in.Stage, in.Notes, in.OwnerID, in.Source,
		in.UTMSource, in.UTMMedium, in.UTMCampaign, inbound).Scan(&id)
	if err != nil {
		return "", false, err
	}
	if in.OwnerID != nil {
		if err = recordOwner(ctx, tx, id, nil, in.OwnerID, actor); err != nil {
			return "", false, err
		}
	}
	if err = audit(ctx, tx, actor, "lead.create", "lead", id, map[string]any{"business_name": in.BusinessName, "stage": in.Stage, "source": in.Source}); err != nil {
		return "", false, err
	}
	return id, true, tx.Commit(ctx)
}

var errBadPhone = errors.New("enter a valid phone number")

func (h *Handler) CreateLead(w http.ResponseWriter, r *http.Request) {
	var in leadIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		bad(w, msg)
		return
	}
	if in.OwnerID == nil {
		me := actorOf(r).ID
		in.OwnerID = &me
	}
	if !h.ownerOK(r, in.OwnerID) {
		bad(w, "the chosen owner is not an active CRM user")
		return
	}
	id, created, err := h.saveNewLead(r.Context(), &in, actorOf(r).ID, false)
	if errors.Is(err, errBadPhone) {
		bad(w, err.Error())
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	l, err := scanLead(h.DB.QueryRow(r.Context(), leadByID, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	status := http.StatusCreated
	if !created {
		l.Duplicate = true
		status = http.StatusOK
	}
	httpx.JSON(w, status, l)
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
	l, err := scanLead(h.DB.QueryRow(r.Context(), leadByID, id))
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
	rows.Close()
	acts, err := h.leadActivities(r.Context(), id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"lead": l, "notes": notes, "activities": acts})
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
	ctx := r.Context()
	var old, oldPhone string
	var oldOwner *string
	if err := h.DB.QueryRow(ctx, `SELECT stage, phone, owner_id::text FROM crm.leads WHERE id=$1::bigint AND deleted_at IS NULL`, id).Scan(&old, &oldPhone, &oldOwner); err != nil {
		httpx.Fail(w, err)
		return
	}
	var dupName string
	err := h.DB.QueryRow(ctx, `
		SELECT business_name FROM crm.leads WHERE phone_norm=crm.norm_phone($2) AND deleted_at IS NULL AND id<>$1::bigint LIMIT 1`,
		id, in.Phone).Scan(&dupName)
	if err == nil {
		conflict(w, "another lead ("+dupName+") already has this phone number")
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, err)
		return
	}
	stage := in.Stage
	if stage == "" {
		stage = old
	}
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		UPDATE crm.leads SET business_name=$2, contact_name=$3, phone=$4, email=NULLIF($5,''), city=NULLIF($6,''),
		       stage=$7, notes=NULLIF($8,''), owner_id=$9::bigint,
		       source=COALESCE(NULLIF($10,''), source),
		       utm_source=COALESCE(NULLIF($11,''), utm_source), utm_medium=COALESCE(NULLIF($12,''), utm_medium),
		       utm_campaign=COALESCE(NULLIF($13,''), utm_campaign),
		       lost_reason = CASE WHEN $7='lost' THEN COALESCE(NULLIF($14,''), lost_reason) ELSE NULL END
		WHERE id=$1::bigint`,
		id, in.BusinessName, in.ContactName, in.Phone, in.Email, in.City, stage, in.Notes, in.OwnerID,
		in.Source, in.UTMSource, in.UTMMedium, in.UTMCampaign, in.LostReason)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	actor := actorOf(r).ID
	if stage != old {
		if _, err = tx.Exec(ctx, `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`,
			id, actor, "Stage changed: "+old+" to "+stage); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if !sameID(oldOwner, in.OwnerID) {
		if err = recordOwner(ctx, tx, id, oldOwner, in.OwnerID, actor); err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err = audit(ctx, tx, actor, "lead.update", "lead", id, map[string]any{
		"business_name": in.BusinessName, "stage": stage, "old_stage": old, "old_phone": oldPhone, "phone": in.Phone,
		"old_owner_id": oldOwner, "owner_id": in.OwnerID}); err != nil {
		httpx.Fail(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		httpx.Fail(w, err)
		return
	}
	l, err := scanLead(h.DB.QueryRow(ctx, leadByID, id))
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
		Stage  string `json:"stage"`
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = clean(in.Reason)
	if !oneOf(in.Stage, leadStages...) {
		bad(w, "unknown stage")
		return
	}
	if tooLong(in.Reason, 300) {
		bad(w, "reason is too long")
		return
	}
	var old string
	if err := h.DB.QueryRow(r.Context(), `SELECT stage FROM crm.leads WHERE id=$1::bigint AND deleted_at IS NULL`, id).Scan(&old); err != nil {
		httpx.Fail(w, err)
		return
	}
	if old != in.Stage {
		if _, err := h.DB.Exec(r.Context(), `
			UPDATE crm.leads SET stage=$2, lost_reason = CASE WHEN $2='lost' THEN NULLIF($3,'') ELSE NULL END WHERE id=$1::bigint`,
			id, in.Stage, in.Reason); err != nil {
			httpx.Fail(w, err)
			return
		}
		body := "Stage changed: " + old + " to " + in.Stage
		if in.Stage == "lost" && in.Reason != "" {
			body += " (" + in.Reason + ")"
		}
		_, _ = h.DB.Exec(r.Context(), `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`, id, actorOf(r).ID, body)
		h.auditNow(r, "lead.stage", "lead", id, map[string]any{"from": old, "to": in.Stage, "reason": in.Reason})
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
		INSERT INTO crm.lead_notes (lead_id, author_id, body)
		SELECT l.id, $2::bigint, $3 FROM crm.leads l WHERE l.id=$1::bigint AND l.deleted_at IS NULL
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

// ClaimLead lets a sales person take a lead that nobody owns.
func (h *Handler) ClaimLead(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	me := actorOf(r).ID
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE crm.leads SET owner_id=$2::bigint WHERE id=$1::bigint AND owner_id IS NULL AND deleted_at IS NULL`, id, me)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		conflict(w, "this lead already has an owner (or was deleted)")
		return
	}
	if err = recordOwner(ctx, tx, id, nil, &me, me); err == nil {
		err = audit(ctx, tx, me, "lead.claim", "lead", id, nil)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	l, err := scanLead(h.DB.QueryRow(ctx, leadByID, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, l)
}

// OwnerHistory lists the owner changes of a lead, newest first.
func (h *Handler) OwnerHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT COALESCE(f.name,''), COALESCE(t.name,''), COALESCE(c.name,'System'), h.created_at
		FROM crm.lead_owner_history h
		LEFT JOIN crm.users f ON f.id=h.from_user LEFT JOIN crm.users t ON t.id=h.to_user LEFT JOIN crm.users c ON c.id=h.changed_by
		WHERE h.lead_id=$1::bigint ORDER BY h.created_at DESC, h.id DESC`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		From      string    `json:"from"`
		To        string    `json:"to"`
		By        string    `json:"by"`
		CreatedAt time.Time `json:"created_at"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.From, &x.To, &x.By, &x.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// DeleteLead hides a lead (soft delete): the row, its notes, calls and history are kept.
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
	tag, err := h.DB.Exec(r.Context(), `UPDATE crm.leads SET deleted_at=now(), deleted_by=$2::bigint WHERE id=$1::bigint AND deleted_at IS NULL`, id, actorOf(r).ID)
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
