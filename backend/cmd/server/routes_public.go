package main

import (
	"github.com/crew/online-pos/backend/internal/catalog"
	"github.com/crew/online-pos/backend/internal/crm"
	"github.com/go-chi/chi/v5"
)

// registerPublic: unauthenticated routes (the customer's QR menu). The qr package defends itself
// (random table tokens, staff-approved sessions, device cookies, rate limits).
func registerPublic(r chi.Router, d *Deps) {
	q := d.QR
	cat := catalog.New(d.DB)
	r.Route("/qr", func(r chi.Router) {
		r.Get("/t/{token}", q.Info)
		r.Post("/t/{token}/join", q.Join)
		r.Get("/session", q.State)
		r.Post("/order", q.PlaceOrder)
		r.Post("/request-bill", q.RequestBill)
		// pay first: price the cart, pay, and only then does the order exist
		r.Post("/t/{token}/quote", q.Quote)
		r.Post("/checkout", q.Checkout)
		r.Post("/checkout/check", q.CheckoutCheck)
		r.Post("/checkout/claim", q.CheckoutClaim)
		r.Post("/checkout/cancel", q.CheckoutCancel)
		r.Post("/push", q.PushSubscribe) // "tell me when my order is ready"
	})

	// menu photos shown on the customer QR menu (only items still on the menu)
	r.Get("/public/items/{id}/image", cat.PublicItemImage)

	// a bill shared with the customer on WhatsApp: a long secret token in the link, read-only page
	r.Get("/public/bill/{token}", d.Orders.PublicBill)

	// lead capture for our website / WhatsApp bot / ad forms: server-to-server with MARKETING_SERVICE_TOKEN,
	// can only create leads. Off when the token is not set.
	r.With(crm.MarketingAuth(d.Cfg.MarketingToken)).Post("/marketing/leads/capture", crm.New(d.DB).CaptureLead)
}
