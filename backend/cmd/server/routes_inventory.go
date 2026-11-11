package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/hooks"
	"github.com/crew/online-pos/backend/internal/inventory"
	"github.com/go-chi/chi/v5"
)

// registerInventory: routes for the "inventory" module. r is already authenticated (RequireUser) and outlet-scoped (X-Outlet-ID).
// Every route needs inventory.manage. Stock is deducted after a paid bill through hooks.AfterPaid.
func registerInventory(r chi.Router, d *Deps) {
	h := inventory.New(d.DB)
	hooks.AfterPaid = append(hooks.AfterPaid, h.DeductForOrder)

	r.Route("/stock", func(r chi.Router) {
		r.Use(auth.RequireFeature(d.DB, "inventory"), auth.Perm("inventory.manage"))
		r.Get("/units", h.Units)

		r.Get("/materials", h.ListMaterials)
		r.Post("/materials", h.CreateMaterial)
		r.Put("/materials/{id}", h.UpdateMaterial)
		r.Delete("/materials/{id}", h.DeleteMaterial)
		r.Post("/materials/{id}/wastage", h.Wastage)
		r.Post("/materials/{id}/adjust", h.Adjust)
		r.Get("/low", h.LowStock)
		r.Get("/valuation", h.Valuation)
		r.Get("/movements", h.Movements)

		r.Get("/suppliers", h.ListSuppliers)
		r.Post("/suppliers", h.CreateSupplier)
		r.Put("/suppliers/{id}", h.UpdateSupplier)
		r.Delete("/suppliers/{id}", h.DeleteSupplier)

		r.Get("/purchases", h.ListPurchases)
		r.Post("/purchases", h.CreatePurchase)
		r.Get("/purchases/{id}", h.GetPurchase)
		r.Post("/purchases/{id}/cancel", h.CancelPurchase)

		r.Get("/recipes", h.ListRecipes)
		r.Get("/recipes/{item_id}", h.GetRecipe)
		r.Put("/recipes/{item_id}", h.SetRecipe)
	})
}
