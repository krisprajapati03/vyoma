// "reports" module for the Admin app: one Reports page (tabs inside), shown for owner + manager.
export default {
  routes: [
    { path: 'reports', component: () => import('@/admin/views/reports/ReportsView.vue'), meta: { perm: 'report.view' } },
  ],
  nav: [
    { to: '/reports', label: 'Reports', perm: 'report.view', group: 'Reports & Settings' },
  ],
}
