// "orders" module for the Admin app: order history, voids, cancellations, bill reprints.
export default {
  routes: [
    { path: 'orders', component: () => import('@/admin/views/orders/OrdersView.vue'), meta: { perm: 'order.void' } },
  ],
  nav: [
    { to: '/orders', label: 'Orders', perm: 'order.void', group: 'Operations' },
  ],
}
