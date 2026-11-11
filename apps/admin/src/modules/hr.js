// "hr" module for the Admin app: Expenses, Employees, Attendance, Advances, Payroll (+ payslip).
// Advances and Payroll need salary.manage (owner only), so managers never see those menu entries.
export default {
  routes: [
    { path: 'expenses', component: () => import('@/views/hr/ExpensesView.vue'), meta: { perm: 'expense.manage' } },
    { path: 'employees', component: () => import('@/views/hr/EmployeesView.vue'), meta: { perm: 'hr.manage' } },
    { path: 'attendance', component: () => import('@/views/hr/AttendanceView.vue'), meta: { perm: 'hr.manage' } },
    { path: 'advances', component: () => import('@/views/hr/AdvancesView.vue'), meta: { perm: 'salary.manage' } },
    { path: 'payroll', component: () => import('@/views/hr/PayrollView.vue'), meta: { perm: 'salary.manage' } },
    { path: 'payroll/:id/payslip', component: () => import('@/views/hr/PayslipView.vue'), meta: { perm: 'salary.manage' } },
  ],
  nav: [
    { to: '/expenses', label: 'Expenses', perm: 'expense.manage', group: 'Back office' },
    { to: '/employees', label: 'Employees', perm: 'hr.manage', group: 'Back office' },
    { to: '/attendance', label: 'Attendance', perm: 'hr.manage', group: 'Back office' },
    { to: '/advances', label: 'Advances', perm: 'salary.manage', group: 'Back office' },
    { to: '/payroll', label: 'Payroll', perm: 'salary.manage', group: 'Back office' },
  ],
}
