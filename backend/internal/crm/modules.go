package crm

import (
	"net/http"
	"sort"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/go-chi/chi/v5"
)

// moduleCatalog is the list of things a plan can switch on or off. The POS really enforces every one of them
// (see auth.ModulePerms). "core" is always included and is not a switch.
var moduleCatalog = []struct{ Key, Label, Desc string }{
	{"staff_mgmt", "Staff and logins", "Owner can create staff logins and manage users"},
	{"hr", "Employees and attendance", "Employee list and daily attendance"},
	{"payroll", "Payroll and salary", "Salary, advances and payslips"},
	{"expenses", "Expenses", "Daily expenses and expense categories"},
	{"inventory", "Inventory and stock", "Raw materials, stock and purchases"},
	{"reports", "Reports", "Sales and business reports"},
	{"qr_ordering", "QR table ordering", "Guests order from the table, staff approve"},
	{"loyalty", "Customers and loyalty points", "Customer list, earn points on every bill, redeem points as discount"},
	{"barcode_scan", "Barcode scanning (kirana shops only)", "Scan a barcode at the counter and the item goes into the bill. Works only for brands set as Kirana / shop, off unless the plan switches it on"},
}

// businessTypes are what the CRM decides when a lead becomes a customer.
var businessTypes = []string{"restaurant", "kirana"}

const coreKey = "core"
const coreLabel = "Billing and POS"
const coreDesc = "Always included: orders, KOT, kitchen screen, bills with GST, split payments, discounts, menu, tables, shifts and outlet settings"

func catalogKey(k string) bool {
	if k == coreKey {
		return true
	}
	for _, m := range moduleCatalog {
		if m.Key == k {
			return true
		}
	}
	return false
}

type moduleInfo struct {
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Description  string   `json:"description"`
	Core         bool     `json:"core"`
	PriceMonthly int64    `json:"price_monthly"`
	PriceYearly  int64    `json:"price_yearly"`
	Unlocks      []string `json:"unlocks"` // what staff can do because of this module
}

// ListModules returns the module catalog with its price list (used to build and price plans).
func (h *Handler) ListModules(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	prices := map[string][2]int64{}
	rows, err := h.DB.Query(ctx, `SELECT module, price_monthly, price_yearly FROM crm.module_prices`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for rows.Next() {
		var k string
		var m, y int64
		if err := rows.Scan(&k, &m, &y); err != nil {
			rows.Close()
			httpx.Fail(w, err)
			return
		}
		prices[k] = [2]int64{m, y}
	}
	rows.Close()
	descr := map[string]string{}
	prow, err := h.DB.Query(ctx, `SELECT code, description FROM core.permissions`)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	for prow.Next() {
		var c, d string
		if err := prow.Scan(&c, &d); err != nil {
			prow.Close()
			httpx.Fail(w, err)
			return
		}
		descr[c] = d
	}
	prow.Close()

	out := []moduleInfo{{Key: coreKey, Label: coreLabel, Description: coreDesc, Core: true,
		PriceMonthly: prices[coreKey][0], PriceYearly: prices[coreKey][1], Unlocks: []string{}}}
	for _, m := range moduleCatalog {
		mi := moduleInfo{Key: m.Key, Label: m.Label, Description: m.Desc, PriceMonthly: prices[m.Key][0], PriceYearly: prices[m.Key][1], Unlocks: []string{}}
		codes := append([]string(nil), auth.ModulePerms[m.Key]...)
		sort.Strings(codes)
		for _, c := range codes {
			if d := descr[c]; d != "" {
				mi.Unlocks = append(mi.Unlocks, d)
			} else {
				mi.Unlocks = append(mi.Unlocks, c)
			}
		}
		out = append(out, mi)
	}
	httpx.JSON(w, http.StatusOK, out)
}

// SetModulePrice changes the suggested price of one module. It does not touch existing plans or invoices.
func (h *Handler) SetModulePrice(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	if !catalogKey(key) {
		httpx.Error(w, http.StatusNotFound, "unknown module")
		return
	}
	var in struct {
		PriceMonthly int64 `json:"price_monthly"`
		PriceYearly  int64 `json:"price_yearly"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.PriceMonthly < 0 || in.PriceYearly < 0 || in.PriceMonthly > 100000000 || in.PriceYearly > 1000000000 {
		bad(w, "prices must be between 0 and a sensible maximum")
		return
	}
	if _, err := h.DB.Exec(r.Context(), `
		INSERT INTO crm.module_prices (module, price_monthly, price_yearly) VALUES ($1,$2,$3)
		ON CONFLICT (module) DO UPDATE SET price_monthly=$2, price_yearly=$3, updated_at=now()`, key, in.PriceMonthly, in.PriceYearly); err != nil {
		httpx.Fail(w, err)
		return
	}
	h.auditNow(r, "module.price", "module", key, in)
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
