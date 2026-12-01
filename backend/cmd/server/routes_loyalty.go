package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/hooks"
	"github.com/crew/online-pos/backend/internal/loyalty"
	"github.com/go-chi/chi/v5"
)

// registerLoyalty: customers and loyalty points (plan module "loyalty", permission customer.manage).
// Points are earned after a paid bill through hooks.AfterPaid; they are redeemed inside the payment itself (orders/bills.go).
func registerLoyalty(r chi.Router, d *Deps) {
	h := loyalty.New(d.DB)
	hooks.AfterPaid = append(hooks.AfterPaid, loyalty.EarnAfterPaid)

	r.Group(func(r chi.Router) {
		r.Use(auth.RequireFeature(d.DB, "loyalty"), auth.Perm("customer.manage"))
		r.Get("/loyalty/settings", h.GetSettings)
		r.With(auth.Perm("settings.manage")).Put("/loyalty/settings", h.PutSettings)

		r.Get("/customers", h.List)
		r.Get("/customers/lookup", h.Lookup)
		r.Get("/customers/{id}/ledger", h.Ledger)
		r.Post("/customers/{id}/adjust", h.Adjust)

		// the cashier puts a customer on the running order (found or created by mobile number)
		r.Post("/orders/{id}/customer", h.Attach)
		r.Delete("/orders/{id}/customer", h.Detach)
	})
}
