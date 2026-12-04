package crm

import (
	"context"
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

var (
	activityKinds    = []string{"call", "follow_up", "demo", "whatsapp", "meeting"}
	activityOutcomes = []string{"", "connected", "not_picked", "busy", "switched_off", "wrong_number", "callback", "interested", "not_interested", "demo_booked"}
)

type activity struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Outcome     string     `json:"outcome"`
	Notes       string     `json:"notes"`
	DurationSec int        `json:"duration_sec"`
	RemindAt    *time.Time `json:"remind_at"`
	RemindDone  bool       `json:"remind_done"`
	User        string     `json:"user"`
	CreatedAt   time.Time  `json:"created_at"`
}

func (h *Handler) leadActivities(ctx context.Context, leadID string) ([]activity, error) {
	rows, err := h.DB.Query(ctx, `
		SELECT a.id::text, a.kind, a.outcome, a.notes, a.duration_sec, a.remind_at, a.remind_done, COALESCE(u.name,'System'), a.created_at
		FROM crm.lead_activities a LEFT JOIN crm.users u ON u.id=a.user_id
		WHERE a.lead_id=$1::bigint ORDER BY a.created_at DESC, a.id DESC`, leadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []activity{}
	for rows.Next() {
		var a activity
		if err := rows.Scan(&a.ID, &a.Kind, &a.Outcome, &a.Notes, &a.DurationSec, &a.RemindAt, &a.RemindDone, &a.User, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddActivity logs a call / follow-up / demo / WhatsApp on a lead, optionally with a reminder.
// Side effects: a first call moves "new" to "contacted"; outcome "demo_booked" moves new/contacted to "demo";
// reminders on this lead that were already due for the same user are marked done.
func (h *Handler) AddActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Kind        string     `json:"kind"`
		Outcome     string     `json:"outcome"`
		Notes       string     `json:"notes"`
		DurationSec int        `json:"duration_sec"`
		RemindAt    *time.Time `json:"remind_at"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Notes = clean(in.Notes)
	switch {
	case !oneOf(in.Kind, activityKinds...):
		bad(w, "choose what you did: call, follow-up, demo, WhatsApp or meeting")
		return
	case !oneOf(in.Outcome, activityOutcomes...):
		bad(w, "unknown outcome")
		return
	case tooLong(in.Notes, 2000):
		bad(w, "notes are too long")
		return
	case in.DurationSec < 0 || in.DurationSec > 6*3600:
		bad(w, "call duration must be between 0 and 6 hours")
		return
	case in.RemindAt != nil && (in.RemindAt.Before(time.Now().Add(-5*time.Minute)) || in.RemindAt.After(time.Now().AddDate(1, 0, 0))):
		bad(w, "the reminder must be in the future (within a year)")
		return
	case in.Outcome == "" && in.Notes == "" && in.RemindAt == nil:
		bad(w, "add an outcome, a note or a reminder")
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

	var stage string
	if err = tx.QueryRow(ctx, `SELECT stage FROM crm.leads WHERE id=$1::bigint AND deleted_at IS NULL FOR UPDATE`, id).Scan(&stage); err != nil {
		httpx.Fail(w, err)
		return
	}
	// earlier reminders that were already due are answered by this activity
	if _, err = tx.Exec(ctx, `UPDATE crm.lead_activities SET remind_done=true
		WHERE lead_id=$1::bigint AND user_id=$2::bigint AND remind_at IS NOT NULL AND NOT remind_done AND remind_at <= now()`, id, me); err != nil {
		httpx.Fail(w, err)
		return
	}
	var a activity
	err = tx.QueryRow(ctx, `
		INSERT INTO crm.lead_activities (lead_id, user_id, kind, outcome, notes, duration_sec, remind_at)
		VALUES ($1::bigint,$2::bigint,$3,$4,$5,$6,$7)
		RETURNING id::text, kind, outcome, notes, duration_sec, remind_at, remind_done, created_at`,
		id, me, in.Kind, in.Outcome, in.Notes, in.DurationSec, in.RemindAt).
		Scan(&a.ID, &a.Kind, &a.Outcome, &a.Notes, &a.DurationSec, &a.RemindAt, &a.RemindDone, &a.CreatedAt)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	a.User = actorOf(r).Name

	next := ""
	switch {
	case in.Outcome == "demo_booked" && (stage == "new" || stage == "contacted"):
		next = "demo"
	case in.Kind == "call" && stage == "new":
		next = "contacted"
	}
	if next != "" {
		if _, err = tx.Exec(ctx, `UPDATE crm.leads SET stage=$2 WHERE id=$1::bigint`, id, next); err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO crm.lead_notes (lead_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3)`,
				id, me, "Stage changed: "+stage+" to "+next+" (after a "+in.Kind+")")
		}
		if err != nil {
			httpx.Fail(w, err)
			return
		}
	}
	if err = audit(ctx, tx, me, "lead.activity", "lead", id, map[string]any{"kind": in.Kind, "outcome": in.Outcome, "activity_id": a.ID}); err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"activity": a, "stage": firstNonEmpty(next, stage)})
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type reminder struct {
	ID           string    `json:"id"`
	LeadID       string    `json:"lead_id"`
	BusinessName string    `json:"business_name"`
	ContactName  string    `json:"contact_name"`
	Phone        string    `json:"phone"`
	Kind         string    `json:"kind"`
	Notes        string    `json:"notes"`
	RemindAt     time.Time `json:"remind_at"`
	Overdue      bool      `json:"overdue"`
}

// Reminders: my follow-ups that are overdue or due before the end of today (India time). A reminder shows for the
// person who set it and for the lead's current owner.
func (h *Handler) Reminders(w http.ResponseWriter, r *http.Request) {
	nowIST := time.Now().In(ist)
	endOfDay := time.Date(nowIST.Year(), nowIST.Month(), nowIST.Day()+1, 0, 0, 0, 0, ist)
	rows, err := h.DB.Query(r.Context(), `
		SELECT a.id::text, l.id::text, l.business_name, l.contact_name, l.phone, a.kind, a.notes, a.remind_at, a.remind_at < now()
		FROM crm.lead_activities a JOIN crm.leads l ON l.id=a.lead_id
		WHERE a.remind_at IS NOT NULL AND NOT a.remind_done AND l.deleted_at IS NULL AND a.remind_at < $2
		  AND (a.user_id=$1::bigint OR l.owner_id=$1::bigint)
		ORDER BY a.remind_at LIMIT 100`, actorOf(r).ID, endOfDay)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []reminder{}
	for rows.Next() {
		var x reminder
		if err := rows.Scan(&x.ID, &x.LeadID, &x.BusinessName, &x.ContactName, &x.Phone, &x.Kind, &x.Notes, &x.RemindAt, &x.Overdue); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, x)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// CompleteReminder marks a reminder done (the person who set it, the lead's owner, or a super admin).
func (h *Handler) CompleteReminder(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	a := actorOf(r)
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE crm.lead_activities x SET remind_done=true
		FROM crm.leads l
		WHERE x.id=$1::bigint AND l.id=x.lead_id AND x.remind_at IS NOT NULL
		  AND ($3='super_admin' OR x.user_id=$2::bigint OR l.owner_id=$2::bigint)`, id, a.ID, a.Role)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "reminder not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
