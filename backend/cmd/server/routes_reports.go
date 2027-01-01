package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/reports"
	"github.com/go-chi/chi/v5"
)

// registerReports: routes for the "reports" module. r is already authenticated (RequireUser) and outlet-scoped (X-Outlet-ID).
// Every report needs report.view (owner + manager) and accepts ?from=&to= (IST dates) and ?format=csv.
func registerReports(r chi.Router, d *Deps) {
	h := reports.New(d.DB)
	v := r.With(auth.Perm("report.view"))
	v.Get("/reports/today", h.Today)
	v.Get("/reports/summary", h.Summary)
	v.Get("/reports/items", h.Items)
	v.Get("/reports/items/daily", h.ItemDaily)
	v.Get("/reports/payments", h.Payments)
	v.Get("/reports/register", h.Register)
	v.Get("/reports/gst", h.GST)
	v.Get("/reports/hourly", h.Hourly)
	v.Get("/reports/staff", h.Staff)
	v.Get("/reports/shifts", h.Shifts)
	v.Get("/reports/discounts", h.Discounts)
	v.Get("/reports/profit", h.Profit)
	v.Get("/reports/export", h.ExportAll)
}
