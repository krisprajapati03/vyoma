// "loyalty" module for the Admin app: customers, points, and the points rules.
const perm = 'customer.manage'

export default {
  routes: [
    { path: 'customers', component: () => import('@/admin/views/loyalty/CustomersView.vue'), meta: { perm } },
  ],
  nav: [
    { to: '/customers', label: 'Customers', perm, group: 'Back office' },
  ],
}
