package main

import (
	"github.com/crew/online-pos/backend/internal/crm"
	"github.com/go-chi/chi/v5"
)

// registerCRM: routes for the CRM app (your company's staff). r is already authenticated as a CRM user
// (auth.KindCRM). Login lives in the auth package: POST /api/crm/auth/login.
// Every route below is wrapped with h.Require(<permission>); the permission map is in internal/crm/perms.go
// and is checked against the user's CURRENT role in the database.
func registerCRM(r chi.Router, d *Deps) {
	h := crm.New(d.DB)
	signedIn := h.Require() // signed-in and active, no specific permission
	req := h.Require

	r.With(signedIn).Get("/crm/access", h.Access)
	r.With(signedIn).Post("/crm/me/password", h.ChangeOwnPassword)
	r.With(signedIn).Get("/crm/staff-options", h.StaffOptions)
	r.With(req("dashboard.view")).Get("/crm/dashboard", h.Dashboard)

	// leads
	r.With(req("leads.view")).Get("/crm/leads", h.ListLeads)
	r.With(req("leads.view")).Get("/crm/leads/{id}", h.GetLead)
	r.With(req("leads.write")).Post("/crm/leads", h.CreateLead)
	r.With(req("leads.write")).Put("/crm/leads/{id}", h.UpdateLead)
	r.With(req("leads.write")).Post("/crm/leads/{id}/stage", h.SetLeadStage)
	r.With(req("leads.write")).Post("/crm/leads/{id}/notes", h.AddLeadNote)
	r.With(req("leads.write")).Delete("/crm/leads/{id}", h.DeleteLead)
	r.With(req("leads.write")).Post("/crm/leads/{id}/claim", h.ClaimLead)
	r.With(req("leads.view")).Get("/crm/leads/{id}/owner-history", h.OwnerHistory)
	r.With(req("leads.write")).Post("/crm/leads/{id}/activities", h.AddActivity)
	r.With(req("leads.view")).Get("/crm/reminders", h.Reminders)
	r.With(req("leads.write")).Post("/crm/reminders/{id}/done", h.CompleteReminder)

	// sales reports (reports.all = everybody, otherwise only your own numbers)
	r.With(req("reports.view")).Get("/crm/reports/agents", h.AgentReport)
	r.With(req("reports.view")).Get("/crm/reports/sources", h.SourceReport)
	r.With(req("reports.view")).Get("/crm/reports/call-attempts", h.CallAttemptsReport)

	// onboarding
	r.With(req("onboarding.create")).Post("/crm/onboarding", h.Onboard)

	// brands, outlets, restaurant users
	r.With(req("brands.view")).Get("/crm/brands", h.ListBrands)
	r.With(req("brands.view")).Get("/crm/brands/{id}", h.GetBrand)
	r.With(req("brands.view")).Get("/crm/brands/{id}/activation", h.BrandActivation)
	r.With(req("brands.view")).Get("/crm/brands/{id}/overview", h.BrandOverview)
	r.With(req("brands.write")).Put("/crm/brands/{id}", h.UpdateBrand)
	r.With(req("brands.status")).Post("/crm/brands/{id}/status", h.SetBrandActive)
	r.With(req("brands.bill_resequencing")).Post("/crm/brands/{id}/bill-resequencing", h.SetBillResequencing)
	r.With(req("outlets.write")).Post("/crm/brands/{id}/outlets", h.AddOutlet)
	r.With(req("outlets.write")).Put("/crm/outlets/{id}", h.UpdateOutlet)
	r.With(req("outlets.status")).Post("/crm/outlets/{id}/status", h.SetOutletStatus)
	r.With(req("users.reset")).Get("/crm/brands/{id}/users", h.BrandUsers)
	r.With(req("users.reset")).Post("/crm/restaurant-users/{id}/reset", h.ResetRestaurantUser)

	// plans
	r.With(req("plans.view")).Get("/crm/modules", h.ListModules)
	r.With(req("plans.write")).Put("/crm/modules/{key}/price", h.SetModulePrice)
	r.With(req("plans.view")).Get("/crm/plans", h.ListPlans)
	r.With(req("plans.write")).Post("/crm/plans", h.CreatePlan)
	r.With(req("plans.write")).Put("/crm/plans/{id}", h.UpdatePlan)
	r.With(req("plans.write")).Post("/crm/plans/{id}/active", h.SetPlanActive)

	// subscriptions
	r.With(req("subscriptions.view")).Get("/crm/subscriptions", h.ListSubscriptions)
	r.With(req("subscriptions.view")).Get("/crm/brands/{id}/subscriptions", h.BrandSubscriptions)
	r.With(req("subscriptions.write", "subscriptions.trial")).Post("/crm/brands/{id}/subscriptions", h.AssignSubscription)
	r.With(req("subscriptions.write")).Post("/crm/subscriptions/{id}/renew", h.RenewSubscription)
	r.With(req("subscriptions.extend")).Post("/crm/subscriptions/{id}/extend", h.ExtendSubscription)
	r.With(req("subscriptions.write")).Post("/crm/subscriptions/{id}/extra-users", h.SetExtraUsers)
	r.With(req("subscriptions.write")).Post("/crm/subscriptions/{id}/cancel", h.CancelSubscription)
	r.With(req("subscriptions.write")).Post("/crm/subscriptions/{id}/change-plan", h.ChangePlan)

	// invoices and payments
	r.With(req("invoices.view")).Get("/crm/invoices", h.ListInvoices)
	r.With(req("invoices.view")).Get("/crm/invoices/{id}", h.GetInvoice)
	r.With(req("invoices.write")).Post("/crm/invoices", h.CreateInvoice)
	r.With(req("invoices.write")).Post("/crm/invoices/{id}/void", h.VoidInvoice)
	r.With(req("payments.write")).Post("/crm/invoices/{id}/payments", h.RecordPayment)

	// support tickets
	r.With(req("tickets.view")).Get("/crm/tickets", h.ListTickets)
	r.With(req("tickets.view")).Get("/crm/tickets/{id}", h.GetTicket)
	r.With(req("tickets.write")).Post("/crm/tickets", h.CreateTicket)
	r.With(req("tickets.write")).Put("/crm/tickets/{id}", h.UpdateTicket)
	r.With(req("tickets.write")).Post("/crm/tickets/{id}/comments", h.AddTicketComment)

	// CRM team and audit log (super admin only)
	r.With(req("team.manage")).Get("/crm/team", h.ListTeam)
	r.With(req("team.manage")).Post("/crm/team", h.CreateTeamUser)
	r.With(req("team.manage")).Put("/crm/team/{id}", h.UpdateTeamUser)
	r.With(req("team.manage")).Post("/crm/team/{id}/reset-password", h.ResetTeamPassword)
	r.With(req("audit.view")).Get("/crm/audit", h.ListAudit)
}
