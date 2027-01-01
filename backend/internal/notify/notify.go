// Package notify stores notifications and pushes them live.
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/push"
	"github.com/crew/online-pos/backend/internal/realtime"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Notifier struct {
	DB  *pgxpool.Pool
	Hub *realtime.Hub
	// Push also rings staff phones that turned notifications on in the Admin app (nil = off).
	Push *push.Service
}

func New(db *pgxpool.Pool, hub *realtime.Hub) *Notifier { return &Notifier{DB: db, Hub: hub} }

// Send saves a notification (shown in the bell list) and pushes it live to the audience roles.
func (n *Notifier) Send(ctx context.Context, outletID string, audience []string, typ, title, body string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	raw, _ := json.Marshal(data)
	var id int64
	var created time.Time
	err := n.DB.QueryRow(ctx, `
		INSERT INTO notify.notifications (outlet_id, audience, type, title, body, data)
		VALUES ($1::bigint,$2,$3,$4,NULLIF($5,''),$6) RETURNING id, created_at`,
		outletID, audience, typ, title, body, raw).Scan(&id, &created)
	if err != nil {
		log.Printf("notify: %v", err)
		return
	}
	if n.Push != nil {
		n.Push.ToRoles(outletID, audience, push.Message{Title: title, Body: body, URL: "/", Tag: fmt.Sprintf("n-%d", id)})
	}
	n.Hub.Publish(outletID, audience, realtime.Event{Type: "notification", Data: map[string]any{
		"id": id, "type": typ, "title": title, "body": body, "data": data, "created_at": created,
	}})
}

// Event pushes a state-change hint (table/KOT changed) without storing it.
func (n *Notifier) Event(outletID string, audience []string, typ string, data any) {
	n.Hub.Publish(outletID, audience, realtime.Event{Type: typ, Data: data})
}

// ---------- HTTP: bell list, mark read, stream ticket ----------

func (n *Notifier) List(w http.ResponseWriter, r *http.Request) {
	c := auth.FromContext(r.Context())
	rows, err := n.DB.Query(r.Context(), `
		SELECT x.id, x.type, x.title, COALESCE(x.body,''), x.data, x.created_at, (nr.user_id IS NOT NULL)
		FROM notify.notifications x
		LEFT JOIN notify.notification_reads nr ON nr.notification_id=x.id AND nr.user_id=$3::bigint
		WHERE x.outlet_id=$1::bigint AND $2 = ANY(x.audience) AND x.created_at > now() - interval '2 days'
		ORDER BY x.id DESC LIMIT 50`, auth.OutletID(r.Context()), c.Role, c.Subject)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	type item struct {
		ID        int64           `json:"id"`
		Type      string          `json:"type"`
		Title     string          `json:"title"`
		Body      string          `json:"body"`
		Data      json.RawMessage `json:"data"`
		CreatedAt time.Time       `json:"created_at"`
		Read      bool            `json:"read"`
	}
	out := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.Type, &it.Title, &it.Body, &it.Data, &it.CreatedAt, &it.Read); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, it)
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (n *Notifier) MarkRead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	c := auth.FromContext(r.Context())
	// an empty list means "mark everything for my role as read"
	_, err := n.DB.Exec(r.Context(), `
		INSERT INTO notify.notification_reads (user_id, notification_id)
		SELECT $1::bigint, x.id FROM notify.notifications x
		WHERE x.outlet_id=$2::bigint AND $3 = ANY(x.audience) AND (cardinality($4::bigint[]) = 0 OR x.id = ANY($4))
		ON CONFLICT DO NOTHING`, c.Subject, auth.OutletID(r.Context()), c.Role, in.IDs)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (n *Notifier) Ticket(w http.ResponseWriter, r *http.Request) {
	c := auth.FromContext(r.Context())
	httpx.JSON(w, http.StatusOK, map[string]string{
		"ticket": n.Hub.NewTicket(c.Subject, auth.OutletID(r.Context()), c.Role),
	})
}
