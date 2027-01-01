// "hr" module for the Admin app: Expenses, Employees, Attendance, Advances, Payroll (+ payslip).
// Advances and Payroll need salary.manage (owner only), so managers never see those menu entries.
export default {
  routes: [
    { path: 'expenses', component: () => import('@/admin/views/hr/ExpensesView.vue'), meta: { perm: 'expense.manage' } },
    { path: 'employees', component: () => import('@/admin/views/hr/EmployeesView.vue'), meta: { perm: 'hr.manage' } },
    { path: 'attendance', component: () => import('@/admin/views/hr/AttendanceView.vue'), meta: { perm: 'hr.manage' } },
    { path: 'advances', component: () => import('@/admin/views/hr/AdvancesView.vue'), meta: { perm: 'salary.manage' } },
    { path: 'payroll', component: () => import('@/admin/views/hr/PayrollView.vue'), meta: { perm: 'salary.manage' } },
    { path: 'payroll/:id/payslip', component: () => import('@/admin/views/hr/PayslipView.vue'), meta: { perm: 'salary.manage' } },
  ],
  nav: [
    { to: '/expenses', label: 'Expenses', perm: 'expense.manage', group: 'Staff & Payroll' },
    { to: '/employees', label: 'Employees', perm: 'hr.manage', group: 'Staff & Payroll' },
    { to: '/attendance', label: 'Attendance', perm: 'hr.manage', group: 'Staff & Payroll' },
    { to: '/advances', label: 'Advances', perm: 'salary.manage', group: 'Staff & Payroll' },
    { to: '/payroll', label: 'Payroll', perm: 'salary.manage', group: 'Staff & Payroll' },
  ],
}
