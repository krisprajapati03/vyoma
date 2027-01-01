package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/go-chi/chi/v5"
)

// registerOrders: orders, KOT, kitchen, bills, payments, shifts, notifications and the staff side of QR ordering.
// r is already authenticated (RequireUser) and outlet-scoped (X-Outlet-ID).
func registerOrders(r chi.Router, d *Deps) {
	o := d.Orders
	q := d.QR
	order := auth.Perm("order.create")
	seeOrders := auth.AnyPerm("order.create", "order.void", "bill.generate", "report.view")

	// taking orders (cashier + waiter)
	r.With(order).Post("/orders/send", o.Send)
	r.With(order).Get("/orders/active", o.Active)
	r.With(order).Get("/tables/{id}/order", o.TableOrder)
	r.With(order).Post("/orders/{id}/request-bill", o.RequestBill)
	r.With(order).Post("/orders/{id}/move", o.Move)
	r.With(order).Post("/orders/{id}/merge", o.Merge)

	// manager: history, void, cancel
	r.With(auth.AnyPerm("order.void", "report.view")).Get("/orders", o.List)
	r.With(seeOrders).Get("/orders/{id}", o.GetOrder)
	r.With(auth.Perm("order.void")).Post("/orders/{id}/items/{itemId}/void", o.VoidItem)
	r.With(auth.Perm("order.cancel")).Post("/orders/{id}/cancel", o.Cancel) // cashier, manager, owner; prints a cancel slip

	// billing (cashier)
	r.With(auth.Perm("bill.generate")).Post("/orders/{id}/bill", o.GenerateBill)
	r.With(auth.AnyPerm("bill.generate", "bill.reprint")).Get("/bills/find", o.FindBills) // cashier: search by bill no
	r.With(auth.AnyPerm("bill.generate", "bill.reprint", "report.view")).Get("/bills/{id}", o.GetBill)
	r.With(auth.Perm("bill.generate")).Post("/bills/{id}/pay", o.Pay)
	r.With(auth.AnyPerm("bill.generate", "bill.reprint")).Post("/bills/{id}/share", o.ShareBill) // link for WhatsApp

	// bill deletion + resequencing (owner only; the routes 403 unless the CRM has turned this on)
	r.With(auth.Perm("bill.delete")).Delete("/bills/{id}", o.DeleteBill)
	r.With(auth.Perm("bill.delete")).Post("/bills/delete-bulk", o.DeleteBillsBulk)
	r.With(auth.Perm("bill.resequence")).Get("/bills/resequence/preview", o.ResequencePreview)
	r.With(auth.Perm("bill.resequence")).Post("/bills/resequence/run", o.ResequenceRun)

	// cash shifts (cashier)
	r.With(auth.Perm("shift.manage")).Get("/shifts/current", o.CurrentShift)
	r.With(auth.Perm("shift.manage")).Post("/shifts/open", o.OpenShift)
	r.With(auth.Perm("shift.manage")).Post("/shifts/close", o.CloseShift)

	// kitchen
	r.With(auth.AnyPerm("kitchen.view", "order.create", "qr.approve")).Get("/kitchen/tickets", o.Tickets)
	r.With(auth.AnyPerm("kitchen.view", "order.create")).Put("/kots/{id}/status", o.KotStatus)
	r.With(auth.AnyPerm("order.create", "order.cancel")).Post("/kots/{id}/cancel", o.CancelKot)
	r.With(auth.Perm("qr.approve")).Post("/kots/{id}/approve", o.ApproveKot)
	r.With(auth.Perm("qr.approve")).Post("/kots/{id}/reject", o.RejectKot)

	// QR ordering: staff side
	r.With(auth.Perm("qr.approve")).Get("/qr/sessions", q.Sessions)
	r.With(auth.Perm("qr.approve")).Post("/qr/sessions/{id}/approve", q.Approve)
	r.With(auth.Perm("qr.approve")).Post("/qr/sessions/{id}/reject", q.Reject)
	r.With(auth.Perm("qr.approve")).Post("/qr/sessions/{id}/close", q.Close)
	// pay-first QR: the cashier confirms UPI / counter payments, which sends the order to the kitchen
	r.With(auth.Perm("bill.generate")).Get("/qr/checkouts", q.Checkouts)
	r.With(auth.Perm("bill.generate")).Post("/qr/checkouts/{id}/confirm", q.CheckoutConfirm)
	r.With(auth.Perm("bill.generate")).Post("/qr/checkouts/{id}/reject", q.CheckoutReject)

	// notifications + live stream ticket (any panel user of the outlet)
	r.Get("/notifications", d.Notifier.List)
	r.Post("/notifications/read", d.Notifier.MarkRead)
	r.Post("/stream/ticket", d.Notifier.Ticket)

	// notifications on this phone even when the app is closed (Web Push)
	r.Get("/push/key", d.Push.Key)
	r.Post("/push/subscribe", d.Push.Subscribe)
	r.Post("/push/unsubscribe", d.Push.Unsubscribe)
}
