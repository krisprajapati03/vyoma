package auth

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Plans decide what a restaurant may use. The CRM sets the plan (plans.features, e.g. {"qr_ordering":true,"inventory":false}).
// A brand with NO subscription row at all (local development) is not limited.

// graceDays is how long the app keeps working after a subscription ends, so a late payment does not stop a busy restaurant.
const graceDays = 3

type featEntry struct {
	feats map[string]bool // "*" = not limited; "_plan" = has a valid plan; other keys = the plan's flags
	exp   time.Time
}

var featCache sync.Map // brandID -> featEntry

func loadFeatures(ctx context.Context, db *pgxpool.Pool, brandID string) (map[string]bool, error) {
	if v, ok := featCache.Load(brandID); ok {
		if e := v.(featEntry); time.Now().Before(e.exp) {
			return e.feats, nil
		}
	}
	var raw map[string]any
	err := db.QueryRow(ctx, `
		SELECT p.features FROM crm.subscriptions s JOIN crm.plans p ON p.id=s.plan_id
		WHERE s.brand_id=$1::bigint AND s.status IN ('trial','active') AND s.ends_at > now() - make_interval(days => $2)
		ORDER BY s.ends_at DESC LIMIT 1`, brandID, graceDays).Scan(&raw)
	feats := map[string]bool{}
	switch {
	case err == nil:
		feats["_plan"] = true
		for k, v := range raw {
			if b, ok := v.(bool); ok {
				feats[k] = b
			}
		}
	case err == pgx.ErrNoRows:
		var total int
		_ = db.QueryRow(ctx, `SELECT count(*) FROM crm.subscriptions WHERE brand_id=$1::bigint`, brandID).Scan(&total)
		if total == 0 {
			feats["*"] = true // not limited (development / no plan yet)
		}
	default:
		return nil, err
	}
	featCache.Store(brandID, featEntry{feats: feats, exp: time.Now().Add(10 * time.Second)})
	return feats, nil
}

// ModulePerms maps each sellable module (a plan flag) to the permissions it unlocks. When the restaurant's plan
// switches a module off, those permissions are removed from every staff member of that restaurant, so the menu
// entry disappears in the apps AND the server refuses the routes. Everything not listed here (orders, KOT,
// kitchen, bills and payments, discounts, menu, tables, shifts, outlet settings) is the always-included core.
var ModulePerms = map[string][]string{
	"staff_mgmt":  {"staff.manage", "role.manage"},
	"hr":          {"hr.manage"},
	"payroll":     {"salary.manage"},
	"expenses":    {"expense.manage"},
	"inventory":   {"inventory.manage"},
	"reports":     {"report.view"},
	"qr_ordering": {"qr.approve"},
	"loyalty":     {"customer.manage"},
}

// stripOffModules drops the permissions of modules the plan does not include. A module the plan does not
// mention stays on (old plans keep working until someone edits them).
func stripOffModules(perms []string, feats map[string]bool) []string {
	if feats["*"] {
		return perms
	}
	off := map[string]bool{}
	for mod, codes := range ModulePerms {
		if on, mentioned := feats[mod]; mentioned && !on {
			for _, c := range codes {
				off[c] = true
			}
		}
	}
	if len(off) == 0 {
		return perms
	}
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		if !off[p] {
			out = append(out, p)
		}
	}
	return out
}

// FeatureOn says whether the brand's plan includes the feature. A feature the plan does not mention is allowed.
func FeatureOn(ctx context.Context, db *pgxpool.Pool, brandID, code string) bool {
	feats, err := loadFeatures(ctx, db, brandID)
	if err != nil {
		return true // never lock a restaurant out because of a database hiccup
	}
	if feats["*"] {
		return true
	}
	if !feats["_plan"] {
		return false // no valid plan
	}
	on, mentioned := feats[code]
	return !mentioned || on
}

// BarcodeFeature is the plan flag for barcode scanning. Unlike other flags it is OFF unless the plan says true,
// because it is an add-on that only kirana (shop) customers buy.
const BarcodeFeature = "barcode_scan"

// BarcodeOn says whether this brand may use barcode scanning: it must be a kirana shop (set in the CRM when the
// lead was converted) AND its plan must include barcode_scan. A hotel never gets it, whatever the plan.
func BarcodeOn(ctx context.Context, db *pgxpool.Pool, brandID string) bool {
	var kind string
	if err := db.QueryRow(ctx, `SELECT business_type FROM core.brands WHERE id=$1::bigint`, brandID).Scan(&kind); err != nil || kind != "kirana" {
		return false
	}
	feats, err := loadFeatures(ctx, db, brandID)
	if err != nil {
		return false
	}
	return feats["*"] || (feats["_plan"] && feats[BarcodeFeature])
}

// FeatureMap returns the on/off state of the named features for the screens.
func FeatureMap(ctx context.Context, db *pgxpool.Pool, brandID string, codes ...string) map[string]bool {
	out := map[string]bool{}
	for _, c := range codes {
		out[c] = FeatureOn(ctx, db, brandID, c)
	}
	return out
}

// billResequencePerms are the POS permissions that only work once a CRM administrator has turned
// Bill Resequencing on for that one restaurant (core.brands.bill_resequencing_enabled). Unlike the
// sellable plan modules above, this is a direct per-restaurant admin switch, off by default and never
// implied by "no plan assigned" (a brand with no subscription is otherwise unlimited).
var billResequencePerms = map[string]bool{"bill.delete": true, "bill.resequence": true}

// BillResequencingOn reads the brand's own switch. It fails CLOSED: any database hiccup, or a brand
// that does not exist, leaves the feature off, because it gates a financially sensitive capability.
func BillResequencingOn(ctx context.Context, db *pgxpool.Pool, brandID string) bool {
	var on bool
	_ = db.QueryRow(ctx, `SELECT bill_resequencing_enabled FROM core.brands WHERE id=$1::bigint`, brandID).Scan(&on)
	return on
}

// stripBillResequencing removes bill.delete / bill.resequence from a permission list when the
// restaurant's switch is off, so the routes and the apps' menus agree with no extra wiring.
func stripBillResequencing(perms []string, on bool) []string {
	if on {
		return perms
	}
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		if !billResequencePerms[p] {
			out = append(out, p)
		}
	}
	return out
}

// RequireFeature blocks a whole group of routes when the plan does not include the feature.
func RequireFeature(db *pgxpool.Pool, code string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := FromContext(r.Context())
			if c == nil || !FeatureOn(r.Context(), db, c.BrandID, code) {
				httpx.Error(w, http.StatusForbidden, "this feature is not included in your plan. Contact support to upgrade")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
