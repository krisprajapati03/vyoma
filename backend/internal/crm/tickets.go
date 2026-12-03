package crm

import (
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

var (
	ticketStatuses   = []string{"open", "in_progress", "resolved", "closed"}
	ticketPriorities = []string{"low", "medium", "high", "urgent"}
)

type ticket struct {
	ID           string     `json:"id"`
	No           int64      `json:"ticket_no"`
	BrandID      *string    `json:"brand_id"`
	Brand        string     `json:"brand"`
	OutletID     *string    `json:"outlet_id"`
	Outlet       string     `json:"outlet"`
	Subject      string     `json:"subject"`
	Description  string     `json:"description"`
	Priority     string     `json:"priority"`
	Status       string     `json:"status"`
	AssignedTo   *string    `json:"assigned_to"`
	AssignedName string     `json:"assigned_name"`
	CreatedBy    string     `json:"created_by"`
	Comments     int        `json:"comments"`
	ResolvedAt   *time.Time `json:"resolved_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

const ticketSelect = `
	SELECT t.id::text, t.id, t.brand_id::text, COALESCE(b.name,''), t.outlet_id::text, COALESCE(o.name,''), t.subject, t.description,
	       t.priority, t.status, t.assigned_to::text, COALESCE(au.name,''), COALESCE(cu.name,''),
	       (SELECT count(*) FROM crm.ticket_comments c WHERE c.ticket_id=t.id), t.resolved_at, t.created_at, t.updated_at
	FROM crm.tickets t LEFT JOIN core.brands b ON b.id=t.brand_id LEFT JOIN core.outlets o ON o.id=t.outlet_id
	LEFT JOIN crm.users au ON au.id=t.assigned_to LEFT JOIN crm.users cu ON cu.id=t.created_by`

func scanTicket(row rowScanner) (ticket, error) {
	var t ticket
	err := row.Scan(&t.ID, &t.No, &t.BrandID, &t.Brand, &t.OutletID, &t.Outlet, &t.Subject, &t.Description, &t.Priority, &t.Status,
		&t.AssignedTo, &t.AssignedName, &t.CreatedBy, &t.Comments, &t.ResolvedAt, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func (h *Handler) ListTickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status, priority, assigned, brand, search := q.Get("status"), q.Get("priority"), q.Get("assigned_to"), q.Get("brand_id"), clean(q.Get("q"))
	if assigned == "me" {
		assigned = actorOf(r).ID
	}
	if (status != "" && status != "active" && !oneOf(status, ticketStatuses...)) || (priority != "" && !oneOf(priority, ticketPriorities...)) ||
		(assigned != "" && assigned != "none" && !httpx.IsID(assigned)) || (brand != "" && !httpx.IsID(brand)) {
		bad(w, "invalid filter")
		return
	}
	limit, offset := pageParams(r, 200, 500)
	rows, err := h.DB.Query(r.Context(), ticketSelect+`
		WHERE ($1='' OR t.status=$1 OR ($1='active' AND t.status IN ('open','in_progress')))
		  AND ($2='' OR t.priority=$2)
		  AND ($3='' OR ($3='none' AND t.assigned_to IS NULL) OR t.assigned_to::text=$3)
		  AND ($4='' OR t.brand_id::text=$4)
		  AND ($5='' OR t.subject ILIKE $5 OR b.name ILIKE $5 OR ('T-' || t.id) ILIKE $5)
		ORDER BY (t.status IN ('open','in_progress')) DESC,
		         CASE t.priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END, t.created_at DESC
		LIMIT $6 OFFSET $7`, status, priority, assigned, brand, likeOrEmpty(search), limit, offset)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []ticket{}
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, t)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type ticketIn struct {
	BrandID     *string `json:"brand_id"`
	OutletID    *string `json:"outlet_id"`
	Subject     string  `json:"subject"`
	Description string  `json:"description"`
	Priority    string  `json:"priority"`
	Status      string  `json:"status"`
	AssignedTo  *string `json:"assigned_to"`
}

func blankNil(s **string) {
	if *s != nil && **s == "" {
		*s = nil
	}
}

// check validates references: the outlet must belong to the brand, the assignee must be an active CRM user.
func (h *Handler) checkTicket(r *http.Request, in *ticketIn) string {
	in.Subject, in.Description = clean(in.Subject), clean(in.Description)
	blankNil(&in.BrandID)
	blankNil(&in.OutletID)
	blankNil(&in.AssignedTo)
	switch {
	case in.Subject == "" || tooLong(in.Subject, 160):
		return "enter a subject (up to 160 characters)"
	case tooLong(in.Description, 4000):
		return "description is too long"
	case in.Priority != "" && !oneOf(in.Priority, ticketPriorities...):
		return "unknown priority"
	case in.Status != "" && !oneOf(in.Status, ticketStatuses...):
		return "unknown status"
	case in.BrandID != nil && !httpx.IsID(*in.BrandID), in.OutletID != nil && !httpx.IsID(*in.OutletID), in.AssignedTo != nil && !httpx.IsID(*in.AssignedTo):
		return "invalid id"
	case in.OutletID != nil && in.BrandID == nil:
		return "choose the restaurant of this outlet"
	}
	ctx := r.Context()
	if in.BrandID != nil {
		var ok bool
		if err := h.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.brands WHERE id=$1::bigint)`, *in.BrandID).Scan(&ok); err != nil || !ok {
			return "the restaurant does not exist"
		}
	}
	if in.OutletID != nil {
		var ok bool
		if err := h.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.outlets WHERE id=$1::bigint AND brand_id=$2::bigint)`, *in.OutletID, *in.BrandID).Scan(&ok); err != nil || !ok {
			return "that outlet does not belong to the restaurant"
		}
	}
	if !h.ownerOK(r, in.AssignedTo) {
		return "the assignee is not an active CRM user"
	}
	return ""
}

func (h *Handler) CreateTicket(w http.ResponseWriter, r *http.Request) {
	var in ticketIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := h.checkTicket(r, &in); msg != "" {
		bad(w, msg)
		return
	}
	if in.Priority == "" {
		in.Priority = "medium"
	}
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO crm.tickets (brand_id, outlet_id, subject, description, priority, assigned_to, created_by)
		VALUES ($1::bigint,$2::bigint,$3,$4,$5,$6::bigint,$7::bigint) RETURNING id::text`,
		in.BrandID, in.OutletID, in.Subject, in.Description, in.Priority, in.AssignedTo, actorOf(r).ID).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "ticket.create", "ticket", id, map[string]any{"subject": in.Subject, "priority": in.Priority})
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) GetTicket(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	t, err := scanTicket(h.DB.QueryRow(r.Context(), ticketSelect+` WHERE t.id=$1::bigint`, id))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	type comment struct {
		ID        string    `json:"id"`
		Author    string    `json:"author"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"created_at"`
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT c.id::text, COALESCE(u.name,'System'), c.body, c.created_at
		FROM crm.ticket_comments c LEFT JOIN crm.users u ON u.id=c.author_id WHERE c.ticket_id=$1::bigint ORDER BY c.created_at`, id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	cs := []comment{}
	for rows.Next() {
		var c comment
		if err := rows.Scan(&c.ID, &c.Author, &c.Body, &c.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		cs = append(cs, c)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ticket": t, "comments": cs})
}

func (h *Handler) UpdateTicket(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in ticketIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := h.checkTicket(r, &in); msg != "" {
		bad(w, msg)
		return
	}
	var oldStatus, oldPriority string
	if err := h.DB.QueryRow(r.Context(), `SELECT status, priority FROM crm.tickets WHERE id=$1::bigint`, id).Scan(&oldStatus, &oldPriority); err != nil {
		httpx.Fail(w, err)
		return
	}
	status, priority := in.Status, in.Priority
	if status == "" {
		status = oldStatus
	}
	if priority == "" {
		priority = oldPriority
	}
	_, err := h.DB.Exec(r.Context(), `
		UPDATE crm.tickets SET brand_id=$2::bigint, outlet_id=$3::bigint, subject=$4, description=$5, priority=$6, status=$7, assigned_to=$8::bigint,
		       resolved_at = CASE WHEN $7 IN ('resolved','closed') THEN COALESCE(resolved_at, now()) ELSE NULL END
		WHERE id=$1::bigint`, id, in.BrandID, in.OutletID, in.Subject, in.Description, priority, status, in.AssignedTo)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "ticket.update", "ticket", id, map[string]any{"status": status, "priority": priority, "assigned_to": in.AssignedTo, "from_status": oldStatus})
	httpx.JSON(w, http.StatusOK, map[string]string{"status": status})
}

func (h *Handler) AddTicketComment(w http.ResponseWriter, r *http.Request) {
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
	if in.Body == "" || tooLong(in.Body, 4000) {
		bad(w, "write a comment (up to 4000 characters)")
		return
	}
	var cid string
	err := h.DB.QueryRow(r.Context(), `INSERT INTO crm.ticket_comments (ticket_id, author_id, body) VALUES ($1::bigint,$2::bigint,$3) RETURNING id::text`,
		id, actorOf(r).ID, in.Body).Scan(&cid)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	_, _ = h.DB.Exec(r.Context(), `UPDATE crm.tickets SET updated_at=now() WHERE id=$1::bigint`, id)
	h.auditNow(r, "ticket.comment", "ticket", id, nil)
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": cid})
}
