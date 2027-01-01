import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '@/stores/auth'
import { moduleRoutes } from '@/admin/modules'

// One app for every restaurant login. What a person sees comes from their permissions:
// owner / manager -> admin screens at "/", cashier -> /pos, waiter -> /waiter, kitchen -> /kitchen.
const HOME = [['panel.admin', '/'], ['panel.pos', '/pos'], ['panel.waiter', '/waiter'], ['panel.kitchen', '/kitchen']]
const homeFor = (can) => HOME.find(([perm]) => can(perm))?.[1] || '/no-access'

const staff = (path, name, view) => ({
  path, component: () => import('@/layouts/StaffLayout.vue'), meta: { perm: `panel.${name}`, staff: true },
  children: [{ path: '', name, component: view }],
})

const routes = [
  { path: '/login', name: 'login', component: () => import('@/views/LoginView.vue'), meta: { public: true } },
  { path: '/no-access', name: 'no-access', component: () => import('@/views/NoAccessView.vue') },
  {
    path: '/',
    component: () => import('@/admin/layouts/AdminLayout.vue'),
    meta: { perm: 'panel.admin' },
    children: [
      { path: '', name: 'home', component: () => import('@/admin/views/DashboardView.vue') },
      { path: 'categories', component: () => import('@/admin/views/CategoriesView.vue'), meta: { perm: 'menu.manage' } },
      { path: 'items', component: () => import('@/admin/views/ItemsView.vue'), meta: { perm: 'menu.manage' } },
      { path: 'addons', component: () => import('@/admin/views/AddonsView.vue'), meta: { perm: 'menu.manage' } },
      { path: 'tables', component: () => import('@/admin/views/TablesView.vue'), meta: { perm: 'table.manage' } },
      { path: 'staff', component: () => import('@/admin/views/StaffView.vue'), meta: { perm: 'staff.manage' } },
      { path: 'settings', component: () => import('@/admin/views/SettingsView.vue'), meta: { perm: 'settings.manage' } },
      ...moduleRoutes,
    ],
  },
  staff('/pos', 'pos', () => import('@/views/PosView.vue')),
  staff('/waiter', 'waiter', () => import('@/views/WaiterView.vue')),
  staff('/kitchen', 'kitchen', () => import('@/views/KitchenView.vue')),
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({ history: createWebHistory(), routes })

// Client-side guard (what to SHOW). The server enforces the same rules on every request.
router.beforeEach(async (to) => {
  const auth = useAuth()
  if (to.meta.public) {
    if (auth.isLoggedIn) { await auth.ensureMe(); if (auth.isLoggedIn) return homeFor(auth.can) }
    return
  }
  if (!auth.isLoggedIn) return { name: 'login', query: to.fullPath !== '/' ? { next: to.fullPath } : {} }
  await auth.ensureMe()
  if (!auth.isLoggedIn) return { name: 'login' }
  const home = homeFor(auth.can)
  if (to.name === 'no-access') return home === '/no-access' ? undefined : home
  if (to.matched.some((r) => r.meta.perm && !auth.can(r.meta.perm))) return home
})

// pos.css (bigger, bolder controls) applies only on the cashier / waiter / kitchen screens
router.afterEach((to) => {
  document.documentElement.classList.toggle('is-staff', to.matched.some((r) => r.meta.staff))
})

window.addEventListener('session-expired', () => {
  useAuth().clear()
  router.push({ name: 'login' })
})

export default router
