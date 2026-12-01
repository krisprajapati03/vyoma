import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '@/stores/auth'
import { moduleRoutes } from '@/modules'

const routes = [
  { path: '/login', name: 'login', component: () => import('@/views/LoginView.vue'), meta: { public: true } },
  { path: '/no-access', name: 'no-access', component: () => import('@/views/NoAccessView.vue') },
  {
    path: '/',
    component: () => import('@/layouts/AdminLayout.vue'),
    meta: { perm: 'panel.admin' },
    children: [
      { path: '', name: 'home', component: () => import('@/views/DashboardView.vue') },
      { path: 'categories', component: () => import('@/views/CategoriesView.vue'), meta: { perm: 'menu.manage' } },
      { path: 'items', component: () => import('@/views/ItemsView.vue'), meta: { perm: 'menu.manage' } },
      { path: 'addons', component: () => import('@/views/AddonsView.vue'), meta: { perm: 'menu.manage' } },
      { path: 'tables', component: () => import('@/views/TablesView.vue'), meta: { perm: 'table.manage' } },
      { path: 'staff', component: () => import('@/views/StaffView.vue'), meta: { perm: 'staff.manage' } },
      { path: 'settings', component: () => import('@/views/SettingsView.vue'), meta: { perm: 'settings.manage' } },
      ...moduleRoutes,
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({ history: createWebHistory(), routes })

// Client-side guard (what to SHOW). The server enforces the same rules on every request.
router.beforeEach(async (to) => {
  const auth = useAuth()
  if (to.meta.public) {
    if (auth.isLoggedIn) { await auth.ensureMe(); return auth.can('panel.admin') ? '/' : '/no-access' }
    return
  }
  if (!auth.isLoggedIn) return { name: 'login', query: to.fullPath !== '/' ? { next: to.fullPath } : {} }
  await auth.ensureMe()
  if (!auth.isLoggedIn) return { name: 'login' }
  if (to.name === 'no-access') return auth.can('panel.admin') ? '/' : undefined
  if (to.matched.some((r) => r.meta.perm && !auth.can(r.meta.perm))) return auth.can('panel.admin') ? '/' : '/no-access'
})

window.addEventListener('session-expired', () => {
  useAuth().clear()
  router.push({ name: 'login' })
})

export default router
