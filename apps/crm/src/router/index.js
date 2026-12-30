import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '@/stores/auth'

// meta.perm = CRM permission needed to open the page (the server enforces the same rule)
const routes = [
  { path: '/login', name: 'login', component: () => import('@/views/LoginView.vue'), meta: { public: true } },
  { path: '/forgot-password', component: () => import('@/views/ForgotPasswordView.vue'), meta: { open: true } },
  { path: '/reset-password', component: () => import('@/views/ResetPasswordView.vue'), meta: { open: true } },
  {
    path: '/',
    component: () => import('@/layouts/CrmLayout.vue'),
    children: [
      { path: '', name: 'home', component: () => import('@/views/DashboardView.vue'), meta: { perm: 'dashboard.view' } },
      { path: 'leads', component: () => import('@/views/LeadsView.vue'), meta: { perm: 'leads.view' } },
      { path: 'reports', component: () => import('@/views/ReportsView.vue'), meta: { perm: 'reports.view' } },
      { path: 'onboarding', component: () => import('@/views/OnboardingView.vue'), meta: { perm: 'onboarding.create', back: '/leads' } },
      { path: 'brands', component: () => import('@/views/BrandsView.vue'), meta: { perm: 'brands.view' } },
      { path: 'brands/:id', component: () => import('@/views/BrandDetailView.vue'), meta: { perm: 'brands.view', back: '/brands' } },
      { path: 'plans', component: () => import('@/views/PlansView.vue'), meta: { perm: 'plans.view' } },
      { path: 'subscriptions', component: () => import('@/views/SubscriptionsView.vue'), meta: { perm: 'subscriptions.view' } },
      { path: 'invoices', component: () => import('@/views/InvoicesView.vue'), meta: { perm: 'invoices.view' } },
      { path: 'invoices/:id', component: () => import('@/views/InvoiceView.vue'), meta: { perm: 'invoices.view', back: '/invoices' } },
      { path: 'tickets', component: () => import('@/views/TicketsView.vue'), meta: { perm: 'tickets.view' } },
      { path: 'tickets/:id', component: () => import('@/views/TicketView.vue'), meta: { perm: 'tickets.view', back: '/tickets' } },
      { path: 'team', component: () => import('@/views/TeamView.vue'), meta: { perm: 'team.manage' } },
      { path: 'audit', component: () => import('@/views/AuditView.vue'), meta: { perm: 'audit.view' } },
      { path: 'no-access', component: () => import('@/views/NoAccessView.vue') },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({ history: createWebHistory(), routes })

router.beforeEach(async (to) => {
  const auth = useAuth()
  if (to.meta.open) return // password pages work signed in or out
  if (to.meta.public) return auth.isLoggedIn ? '/' : undefined
  if (!auth.isLoggedIn) return { name: 'login' }
  await auth.ensureMe()
  if (!auth.isLoggedIn) return { name: 'login' }
  const perm = to.meta.perm
  if (perm && !auth.can(perm)) return to.path === '/' ? '/no-access' : '/'
})

window.addEventListener('session-expired', () => {
  useAuth().clear()
  router.push({ name: 'login' })
})

export default router
