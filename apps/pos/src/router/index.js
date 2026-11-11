import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '@/stores/auth'

// Every staff member has exactly one panel. Where each role lands:
const HOME = [['panel.pos', '/pos'], ['panel.waiter', '/waiter'], ['panel.kitchen', '/kitchen']]
const homeFor = (can) => HOME.find(([perm]) => can(perm))?.[1] || null

const routes = [
  { path: '/login', name: 'login', component: () => import('@/views/LoginView.vue'), meta: { public: true } },
  { path: '/no-access', name: 'no-access', component: () => import('@/views/NoAccessView.vue') },
  { path: '/', name: 'home', component: () => import('@/views/NoAccessView.vue') },
  { path: '/pos', component: () => import('@/layouts/StaffLayout.vue'), meta: { perm: 'panel.pos' },
    children: [{ path: '', name: 'pos', component: () => import('@/views/PosView.vue') }] },
  { path: '/waiter', component: () => import('@/layouts/StaffLayout.vue'), meta: { perm: 'panel.waiter' },
    children: [{ path: '', name: 'waiter', component: () => import('@/views/WaiterView.vue') }] },
  { path: '/kitchen', component: () => import('@/layouts/StaffLayout.vue'), meta: { perm: 'panel.kitchen' },
    children: [{ path: '', name: 'kitchen', component: () => import('@/views/KitchenView.vue') }] },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({ history: createWebHistory(), routes })

// Client-side guard (what to SHOW). The server enforces the same rules on every request.
router.beforeEach(async (to) => {
  const auth = useAuth()
  if (to.meta.public) {
    if (auth.isLoggedIn) { await auth.ensureMe(); return homeFor(auth.can) || '/no-access' }
    return
  }
  if (!auth.isLoggedIn) return { name: 'login', query: to.fullPath !== '/' ? { next: to.fullPath } : {} }
  await auth.ensureMe()
  if (!auth.isLoggedIn) return { name: 'login' }
  const home = homeFor(auth.can)
  if (to.name === 'home') return home || '/no-access'
  if (to.name === 'no-access') return home || undefined
  if (to.matched.some((r) => r.meta.perm && !auth.can(r.meta.perm))) return home || '/no-access'
})

window.addEventListener('session-expired', () => {
  useAuth().clear()
  router.push({ name: 'login' })
})

export default router
