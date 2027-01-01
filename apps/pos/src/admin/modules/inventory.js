// "inventory" module for the Admin app: stock, purchases, suppliers, recipes, stock history.
const perm = 'inventory.manage'
const group = 'Back office'

export default {
  routes: [
    { path: 'stock', component: () => import('@/admin/views/inventory/StockView.vue'), meta: { perm } },
    { path: 'purchases', component: () => import('@/admin/views/inventory/PurchasesView.vue'), meta: { perm } },
    { path: 'suppliers', component: () => import('@/admin/views/inventory/SuppliersView.vue'), meta: { perm } },
    { path: 'recipes', component: () => import('@/admin/views/inventory/RecipesView.vue'), meta: { perm } },
    { path: 'stock-history', component: () => import('@/admin/views/inventory/MovementsView.vue'), meta: { perm } },
  ],
  nav: [
    { to: '/stock', label: 'Stock', perm, group },
    { to: '/purchases', label: 'Purchases', perm, group },
    { to: '/suppliers', label: 'Suppliers', perm, group },
    { to: '/recipes', label: 'Recipes', perm, group },
    { to: '/stock-history', label: 'Stock history', perm, group },
  ],
}
