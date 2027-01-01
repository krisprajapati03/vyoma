package crm

import "sort"

// Fixed CRM RBAC. super_admin may do everything; the other roles get exactly what is listed here.
// Every route in routes_crm.go is wrapped with Require(<permission>), checked on the server.
var rolePerms = map[string][]string{
	"sales": {
		"dashboard.view",
		"leads.view", "leads.write",
		"onboarding.create",
		"brands.view", "brands.write", "outlets.write",
		"plans.view",
		"subscriptions.view", "subscriptions.trial",
		"reports.view",
	},
	"support": {
		"dashboard.view",
		"brands.view",
		"subscriptions.view", "subscriptions.extend",
		"tickets.view", "tickets.write",
		"users.reset",
	},
	"finance": {
		"dashboard.view",
		"plans.view",
		"subscriptions.view", "subscriptions.write", "subscriptions.extend",
		"invoices.view", "invoices.write", "payments.write",
	},
}

// every permission code that exists (super_admin holds all of them)
var allPerms = []string{
	"dashboard.view",
	"leads.view", "leads.write",
	"onboarding.create",
	"brands.view", "brands.write", "brands.status", "outlets.write", "outlets.status",
	// bill deletion + resequencing is a separate, more sensitive switch than ordinary brand edits:
	// only super_admin holds it (not given to any role in rolePerms above)
	"brands.bill_resequencing",
	"plans.view", "plans.write",
	"subscriptions.view", "subscriptions.trial", "subscriptions.write", "subscriptions.extend",
	"invoices.view", "invoices.write", "payments.write",
	"tickets.view", "tickets.write",
	"users.reset",
	"team.manage",
	"audit.view",
	"reports.view", "reports.all", // reports.all = see everybody's numbers; reports.view alone = only your own
}

var validRoles = []string{"super_admin", "sales", "support", "finance"}

// Can reports whether a CRM role holds a permission.
func Can(role, perm string) bool {
	if role == "super_admin" {
		for _, p := range allPerms {
			if p == perm {
				return true
			}
		}
		return false
	}
	for _, p := range rolePerms[role] {
		if p == perm {
			return true
		}
	}
	return false
}

// PermsFor lists the permissions of a role (sorted).
func PermsFor(role string) []string {
	var out []string
	if role == "super_admin" {
		out = append(out, allPerms...)
	} else {
		out = append(out, rolePerms[role]...)
	}
	sort.Strings(out)
	if out == nil {
		out = []string{}
	}
	return out
}

func validRole(r string) bool {
	for _, x := range validRoles {
		if x == r {
			return true
		}
	}
	return false
}
