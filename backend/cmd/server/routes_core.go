package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/billing"
	"github.com/crew/online-pos/backend/internal/catalog"
	"github.com/crew/online-pos/backend/internal/staff"
	"github.com/go-chi/chi/v5"
)

// registerBrandRoutes: signed-in restaurant users, NOT tied to one outlet.
func registerBrandRoutes(r chi.Router, d *Deps) {
	cat := catalog.New(d.DB)
	staffH := staff.New(d.DB, d.Guard.Flush)
	r.Get("/me", cat.Me)
	r.Get("/outlets", cat.ListOutlets)
	r.With(auth.Perm("staff.manage")).Get("/roles", staffH.ListRoles)
	r.With(auth.Perm("staff.manage")).Get("/users", staffH.ListUsers)
	r.With(auth.Perm("staff.manage")).Post("/users", staffH.CreateUser)
	r.With(auth.Perm("staff.manage")).Put("/users/{id}", staffH.UpdateUser)
}

// registerOutletRoutes: everything that works inside ONE outlet (X-Outlet-ID header, checked against the user).
func registerOutletRoutes(r chi.Router, d *Deps) {
	cat := catalog.New(d.DB).WithIP(d.IP)
	billH := billing.NewHandler(d.DB)
	menuOrOrder := auth.AnyPerm("menu.manage", "order.create")
	tableView := auth.AnyPerm("table.view", "table.manage")

	r.Get("/outlet", cat.GetOutlet)
	r.With(auth.Perm("settings.manage")).Put("/outlet", cat.UpdateOutlet)
	// the restaurant's own Razorpay keys (online payment on the QR menu)
	r.With(auth.Perm("settings.manage")).Get("/outlet/gateway", d.QR.GetGateway)
	r.With(auth.Perm("settings.manage")).Put("/outlet/gateway", d.QR.SetGateway)
	r.With(auth.Perm("settings.manage")).Delete("/outlet/gateway", d.QR.DeleteGateway)
	r.Get("/setup/status", cat.SetupStatus)

	// network lock: which public IP addresses the POS staff of this outlet may use
	r.With(auth.Perm("settings.manage")).Get("/outlet/network", cat.NetworkInfo)
	r.With(auth.Perm("settings.manage")).Post("/outlet/network/rules", cat.AddIPRule)
	r.With(auth.Perm("settings.manage")).Delete("/outlet/network/rules/{id}", cat.DeleteIPRule)
	r.With(auth.Perm("settings.manage")).Put("/outlet/network/lock", cat.SetIPLock)

	r.With(auth.Perm("order.create")).Get("/menu", cat.Menu)

	r.With(menuOrOrder).Get("/categories", cat.ListCategories)
	r.With(auth.Perm("menu.manage")).Post("/categories", cat.CreateCategory)
	r.With(auth.Perm("menu.manage")).Put("/categories/{id}", cat.UpdateCategory)
	r.With(auth.Perm("menu.manage")).Delete("/categories/{id}", cat.DeleteCategory)

	r.With(auth.Perm("menu.manage")).Get("/items", cat.ListItems)
	r.With(auth.Perm("menu.manage")).Post("/items", cat.CreateItem)
	r.With(auth.Perm("menu.manage")).Put("/items/{id}", cat.UpdateItem)
	r.With(auth.Perm("menu.manage")).Delete("/items/{id}", cat.DeleteItem)
	r.With(auth.Perm("menu.manage")).Put("/items/{id}/outlet", cat.SetOutletItem)
	r.With(auth.Perm("menu.manage")).Put("/items/{id}/image", cat.SetItemImage)
	r.With(auth.Perm("menu.manage")).Delete("/items/{id}/image", cat.DeleteItemImage)

	// sizes (variants) and add-ons (modifier groups)
	r.With(auth.Perm("menu.manage")).Get("/items/{id}/options", cat.GetItemOptions)
	r.With(auth.Perm("menu.manage")).Put("/items/{id}/options", cat.SetItemOptions)
	r.With(auth.Perm("menu.manage")).Get("/modifier-groups", cat.ListGroups)
	r.With(auth.Perm("menu.manage")).Post("/modifier-groups", cat.CreateGroup)
	r.With(auth.Perm("menu.manage")).Put("/modifier-groups/{id}", cat.UpdateGroup)
	r.With(auth.Perm("menu.manage")).Delete("/modifier-groups/{id}", cat.DeleteGroup)

	r.With(tableView).Get("/areas", cat.ListAreas)
	r.With(auth.Perm("table.manage")).Post("/areas", cat.CreateArea)
	r.With(auth.Perm("table.manage")).Put("/areas/{id}", cat.UpdateArea)
	r.With(auth.Perm("table.manage")).Delete("/areas/{id}", cat.DeleteArea)

	r.With(tableView).Get("/tables", cat.ListTables)
	r.With(auth.Perm("table.manage")).Post("/tables", cat.CreateTable)
	r.With(auth.Perm("table.manage")).Post("/tables/bulk", cat.BulkTables)
	r.With(auth.Perm("table.manage")).Put("/tables/{id}", cat.UpdateTable)
	r.With(auth.Perm("table.manage")).Delete("/tables/{id}", cat.DeleteTable)
	r.With(auth.Perm("table.manage")).Post("/tables/{id}/regenerate-qr", cat.RegenerateQR)

	r.With(auth.AnyPerm("bill.generate", "order.create")).Post("/bills/preview", billH.Preview)
}
