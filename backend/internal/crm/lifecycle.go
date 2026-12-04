package crm

import (
	"context"
	"log"
	"net/http"
	"time"
)

// syncLeadStages makes the lead stage follow the restaurant's subscription:
//
//	trial -> trial | active / past due -> paid | ended trial -> trial_expired | ended paid plan -> not_renewed
//
// brandID "" checks every restaurant, otherwise only that one. Leads that are "lost", deleted or have no
// subscription are left alone. Each change writes a "System:" line on the lead. Returns how many leads moved.
func syncLeadStages(ctx context.Context, q querier, brandID string) (int, error) {
	rows, err := q.Query(ctx, `
		WITH t AS (
			SELECT l.id AS lead_id, l.stage AS old_stage,
			       CASE cs.eff
			         WHEN 'trial' THEN 'trial'
			         WHEN 'active' THEN 'paid'
			         WHEN 'past_due' THEN 'paid'
			         WHEN 'expired' THEN CASE WHEN cs.raw_status='trial' THEN 'trial_expired' ELSE 'not_renewed' END
			         WHEN 'cancelled' THEN CASE WHEN l.stage IN ('paid','not_renewed') THEN 'not_renewed' ELSE 'trial_expired' END
			       END AS new_stage
			FROM core.brands b JOIN crm.leads l ON l.id=b.lead_id `+curSub+`
			WHERE l.deleted_at IS NULL AND l.stage<>'lost' AND ($1='' OR b.id=$1::bigint)
		), upd AS (
			UPDATE crm.leads l SET stage=t.new_stage FROM t
			WHERE l.id=t.lead_id AND t.new_stage IS NOT NULL AND t.new_stage<>t.old_stage
			RETURNING l.id, t.old_stage, t.new_stage
		), note AS (
			INSERT INTO crm.lead_notes (lead_id, body)
			SELECT id, 'System: stage changed ' || old_stage || ' to ' || new_stage || ' (restaurant subscription)' FROM upd
			RETURNING 1
		)
		SELECT count(*) FROM upd`, brandID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}

// syncLeadStage is called inside the subscription / payment handlers right after they change a subscription.
func syncLeadStage(r *http.Request, q querier, brandID string) {
	if _, err := syncLeadStages(r.Context(), q, brandID); err != nil {
		log.Printf("crm lifecycle: %v", err)
	}
}

// RunLifecycle re-checks every lead against its subscription at start and then every hour, so a trial that ended
// or a plan that was not renewed moves its lead without anybody opening the screen. It is safe to run on every
// instance and to repeat (it only changes leads whose stage is wrong).
func (h *Handler) RunLifecycle(ctx context.Context) {
	run := func() {
		c, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if n, err := syncLeadStages(c, h.DB, ""); err != nil {
			log.Printf("crm lifecycle: %v", err)
		} else if n > 0 {
			log.Printf("crm lifecycle: moved %d lead(s) to match their subscription", n)
		}
	}
	run()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
