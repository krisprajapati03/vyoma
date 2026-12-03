package crm

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
)

type plan struct {
	ID               string          `json:"id"`
	Code             string          `json:"code"`
	Name             string          `json:"name"`
	PriceMonthly     int64           `json:"price_monthly"`
	PriceYearly      int64           `json:"price_yearly"`
	MaxOutlets       int             `json:"max_outlets"`
	MaxUsers         int             `json:"max_users"`
	ExtraUserMonthly int64           `json:"extra_user_monthly"` // paise per extra user per month, 0 = not sold
	ExtraUserYearly  int64           `json:"extra_user_yearly"`
	Features         json.RawMessage `json:"features"`
	IsActive         bool            `json:"is_active"`
	Brands           int             `json:"brands"` // brands whose current subscription uses this plan
	CreatedAt        time.Time       `json:"created_at"`
}

func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(r.Context(), `
		SELECT p.id::text, p.code, p.name, p.price_monthly, p.price_yearly, p.max_outlets, p.max_users,
		       p.extra_user_monthly, p.extra_user_yearly, p.features, p.is_active,
		       (SELECT count(*) FROM core.brands b `+curSub+` WHERE cs.plan_id=p.id AND cs.eff IN ('trial','active')), p.created_at
		FROM crm.plans p ORDER BY p.is_active DESC, p.price_monthly, p.name`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	defer rows.Close()
	out := []plan{}
	for rows.Next() {
		var p plan
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.PriceMonthly, &p.PriceYearly, &p.MaxOutlets, &p.MaxUsers, &p.ExtraUserMonthly, &p.ExtraUserYearly, &p.Features, &p.IsActive, &p.Brands, &p.CreatedAt); err != nil {
			httpx.Fail(w, err)
			return
		}
		out = append(out, p)
	}
	httpx.JSON(w, http.StatusOK, out)
}

type planIn struct {
	Code             string          `json:"code"`
	Name             string          `json:"name"`
	PriceMonthly     int64           `json:"price_monthly"`
	PriceYearly      int64           `json:"price_yearly"`
	MaxOutlets       int             `json:"max_outlets"`
	MaxUsers         int             `json:"max_users"`
	ExtraUserMonthly int64           `json:"extra_user_monthly"`
	ExtraUserYearly  int64           `json:"extra_user_yearly"`
	Features         map[string]bool `json:"features"`
	IsActive         *bool           `json:"is_active"`
}

var (
	planCodeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,29}$`)
	featureRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)
)

func (in *planIn) validate(needCode bool) string {
	in.Code, in.Name = clean(in.Code), clean(in.Name)
	switch {
	case needCode && !planCodeRe.MatchString(in.Code):
		return "code must be 2 to 30 characters: lowercase letters, digits, - or _"
	case in.Name == "" || tooLong(in.Name, 60):
		return "enter the plan name"
	case in.PriceMonthly < 0 || in.PriceYearly < 0 || in.PriceMonthly > 100000000 || in.PriceYearly > 1000000000:
		return "prices must be between 0 and a sensible maximum"
	case in.MaxOutlets < 1 || in.MaxOutlets > 1000:
		return "max outlets must be between 1 and 1000"
	case in.MaxUsers < 1 || in.MaxUsers > 10000:
		return "max users must be between 1 and 10000"
	case in.ExtraUserMonthly < 0 || in.ExtraUserYearly < 0 || in.ExtraUserMonthly > 10000000 || in.ExtraUserYearly > 100000000:
		return "the extra user price must be between 0 and a sensible maximum (0 = this plan does not sell extra users)"
	case len(in.Features) > 40:
		return "too many feature flags"
	}
	for k := range in.Features {
		if !featureRe.MatchString(k) {
			return "feature names use lowercase letters, digits and _ only"
		}
	}
	return ""
}

func (h *Handler) CreatePlan(w http.ResponseWriter, r *http.Request) {
	var in planIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(true); msg != "" {
		bad(w, msg)
		return
	}
	if in.Features == nil {
		in.Features = map[string]bool{}
	}
	feat, _ := json.Marshal(in.Features)
	active := in.IsActive == nil || *in.IsActive
	var id string
	err := h.DB.QueryRow(r.Context(), `
		INSERT INTO crm.plans (code, name, price_monthly, price_yearly, max_outlets, max_users, extra_user_monthly, extra_user_yearly, features, is_active)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10) RETURNING id::text`,
		in.Code, in.Name, in.PriceMonthly, in.PriceYearly, in.MaxOutlets, in.MaxUsers, in.ExtraUserMonthly, in.ExtraUserYearly, string(feat), active).Scan(&id)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "plan.create", "plan", id, in)
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *Handler) UpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in planIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	if msg := in.validate(false); msg != "" {
		bad(w, msg)
		return
	}
	if in.Features == nil {
		in.Features = map[string]bool{}
	}
	feat, _ := json.Marshal(in.Features)
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE crm.plans SET name=$2, price_monthly=$3, price_yearly=$4, max_outlets=$5, max_users=$6,
		       extra_user_monthly=$7, extra_user_yearly=$8, features=$9::jsonb WHERE id=$1::bigint`,
		id, in.Name, in.PriceMonthly, in.PriceYearly, in.MaxOutlets, in.MaxUsers, in.ExtraUserMonthly, in.ExtraUserYearly, string(feat))
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	h.auditNow(r, "plan.update", "plan", id, in)
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) SetPlanActive(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		IsActive *bool `json:"is_active"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.IsActive == nil {
		bad(w, "say whether the plan is active")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `UPDATE crm.plans SET is_active=$2 WHERE id=$1::bigint`, id, *in.IsActive)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	action := "plan.deactivate"
	if *in.IsActive {
		action = "plan.activate"
	}
	h.auditNow(r, action, "plan", id, nil)
	httpx.JSON(w, http.StatusOK, map[string]bool{"is_active": *in.IsActive})
}
