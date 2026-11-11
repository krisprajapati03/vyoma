package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/expense"
	"github.com/crew/online-pos/backend/internal/hr"
	"github.com/go-chi/chi/v5"
)

// registerHR: routes for expenses, employees, attendance, advances and payroll.
// r is already authenticated (RequireUser) and outlet-scoped (X-Outlet-ID).
//
//	expense.manage  expenses and categories
//	hr.manage       employees and attendance
//	salary.manage   advances, payroll, payslips (owner only)
func registerHR(r chi.Router, d *Deps) {
	ex := expense.New(d.DB)
	r.Group(func(r chi.Router) {
		r.Use(auth.Perm("expense.manage"))
		r.Get("/expense-categories", ex.ListCategories)
		r.Post("/expense-categories", ex.CreateCategory)
		r.Put("/expense-categories/{id}", ex.UpdateCategory)
		r.Delete("/expense-categories/{id}", ex.DeleteCategory)
		r.Get("/expenses", ex.List)
		r.Get("/expenses/summary", ex.Summary)
		r.Post("/expenses", ex.Create)
		r.Put("/expenses/{id}", ex.Update)
		r.Delete("/expenses/{id}", ex.Delete)
	})

	h := hr.New(d.DB)
	r.Group(func(r chi.Router) {
		r.Use(auth.Perm("hr.manage"))
		r.Get("/employees", h.ListEmployees)
		r.Get("/employees/login-users", h.ListLoginUsers)
		r.Post("/employees", h.CreateEmployee)
		r.Put("/employees/{id}", h.UpdateEmployee)
		r.Delete("/employees/{id}", h.DeleteEmployee)
		r.Get("/attendance", h.DaySheet)
		r.Get("/attendance/month", h.MonthGrid)
		r.Put("/attendance", h.Mark)
		r.Post("/attendance/bulk", h.MarkBulk)
		r.Delete("/attendance", h.ClearMark)
	})
	r.Group(func(r chi.Router) {
		r.Use(auth.Perm("salary.manage"))
		r.Get("/advances", h.ListAdvances)
		r.Get("/advances/balances", h.Balances)
		r.Post("/advances", h.CreateAdvance)
		r.Put("/advances/{id}", h.UpdateAdvance)
		r.Delete("/advances/{id}", h.DeleteAdvance)
		r.Get("/payroll", h.ListPayroll)
		r.Post("/payroll/generate", h.Generate)
		r.Get("/payroll/{id}", h.GetPayslip)
		r.Put("/payroll/{id}", h.UpdateLine)
		r.Delete("/payroll/{id}", h.DeleteLine)
		r.Post("/payroll/{id}/pay", h.Pay)
	})
}
