<script setup>
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuth } from '@/stores/auth'
import { setTheme } from '@shared/theme/palette.js'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { roleLabel } from '@/lib/format'
import Modal from '@shared/ui/Modal.vue'

const auth = useAuth()
const route = useRoute()
const router = useRouter()
const toast = useToast()
const open = ref(false)

// the menu only lists pages this role is allowed to open
const nav = [
  { to: '/', label: 'Dashboard', perm: 'dashboard.view', exact: true },
  { to: '/leads', label: 'Leads', perm: 'leads.view', group: 'Sales' },
  { to: '/onboarding', label: 'Onboard restaurant', perm: 'onboarding.create', group: 'Sales' },
  { to: '/brands', label: 'Restaurants', perm: 'brands.view', group: 'Customers' },
  { to: '/subscriptions', label: 'Subscriptions', perm: 'subscriptions.view', group: 'Customers' },
  { to: '/tickets', label: 'Support tickets', perm: 'tickets.view', group: 'Customers' },
  { to: '/plans', label: 'Plans', perm: 'plans.view', group: 'Billing' },
  { to: '/invoices', label: 'Invoices', perm: 'invoices.view', group: 'Billing' },
  { to: '/team', label: 'CRM team', perm: 'team.manage', group: 'Admin' },
  { to: '/audit', label: 'Audit log', perm: 'audit.view', group: 'Admin' },
]
const links = computed(() => nav.filter((n) => auth.can(n.perm)))
const isActive = (l) => (l.exact ? route.path === l.to : route.path === l.to || route.path.startsWith(l.to + '/'))
watch(() => route.path, () => { open.value = false })

// One Back button for every inner page: detail pages, and lists opened for one restaurant (?brand=).
// It goes to the page you came from (restaurant -> invoice -> Back = restaurant). If the page was opened
// directly (no history), it goes to a sensible parent instead.
const backTo = computed(() => route.meta.back || (route.query.brand ? '/brands/' + route.query.brand : ''))
function goBack() {
  if (window.history.state?.back) router.back()
  else router.push(backTo.value)
}

const toggleTheme = () => setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark')
async function logout() { await auth.logout(); router.replace('/login') }

const pw = ref(null)
const busy = ref(false)
async function changePassword() {
  busy.value = true
  try {
    await api('/crm/me/password', { method: 'POST', body: { current_password: pw.value.current, new_password: pw.value.next } })
    toast.ok('Password changed')
    pw.value = null
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="shell">
    <header class="top">
      <button class="btn btn-ghost burger" aria-label="Menu" @click="open = !open">☰</button>
      <strong class="brand">Vyoma CRM</strong>
      <span class="spacer" />
      <span class="muted hide-sm"><b>{{ auth.me?.name }}</b> · {{ roleLabel(auth.role) }}</span>
      <button class="btn btn-ghost btn-sm" title="Light / dark" @click="toggleTheme">◐</button>
      <button class="btn btn-outline btn-sm" @click="pw = { current: '', next: '' }">Password</button>
      <button class="btn btn-secondary btn-sm" @click="logout">Sign out</button>
    </header>

    <div class="body">
      <div v-if="open" class="scrim" @click="open = false" />
      <aside class="side" :class="{ open }">
        <template v-for="(l, i) in links" :key="l.to">
          <div v-if="l.group && l.group !== links[i - 1]?.group" class="grp">{{ l.group }}</div>
          <router-link :to="l.to" class="nav" :class="{ on: isActive(l) }">{{ l.label }}</router-link>
        </template>
      </aside>
      <main class="main">
        <div v-if="backTo" class="backbar noprint"><button class="btn btn-outline btn-sm" @click="goBack">← Back</button></div>
        <router-view :key="route.fullPath" />
      </main>
    </div>

    <Modal v-if="pw" title="Change my password" @close="pw = null">
      <form id="pwform" class="stack" @submit.prevent="changePassword">
        <label class="field"><span class="label">Current password</span><input v-model="pw.current" class="input" type="password" autocomplete="current-password" required /></label>
        <label class="field"><span class="label">New password</span><input v-model="pw.next" class="input" type="password" autocomplete="new-password" minlength="8" required /><span class="hint">At least 8 characters.</span></label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="pw = null">Cancel</button>
        <button class="btn" form="pwform" :disabled="busy">Save</button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.shell { height: 100dvh; display: flex; flex-direction: column; }
.top {
  display: flex; align-items: center; gap: 8px; padding: 8px 14px; min-height: 52px;
  background: var(--c-surface); border-bottom: 1px solid var(--c-border); z-index: 20;
}
.brand { font-size: 16px; }
.burger { display: none; font-size: 20px; padding: 4px 10px; }
.body { flex: 1; min-height: 0; display: flex; position: relative; }
.side {
  width: 230px; flex-shrink: 0; padding: 12px; display: flex; flex-direction: column; gap: 4px;
  background: var(--c-surface); border-right: 1px solid var(--c-border); overflow: auto;
}
.grp { margin: 10px 12px 2px; font-size: 11px; font-weight: 700; letter-spacing: .6px; text-transform: uppercase; color: var(--c-text-faint); }
.nav { padding: 10px 12px; border-radius: 10px; text-decoration: none; font-weight: 600; color: var(--c-text-muted); }
.nav:hover { background: var(--c-hover); color: var(--c-text); }
.nav.on { background: var(--c-active); color: var(--c-on-active); }
.main { flex: 1; min-width: 0; overflow: auto; padding-bottom: env(safe-area-inset-bottom); }
.scrim { display: none; }
.backbar { padding: 12px 16px 0; }
@media print { .backbar { display: none !important; } }

@media (max-width: 860px) {
  .burger { display: inline-flex; }
  .side {
    position: absolute; z-index: 30; top: 0; bottom: 0; left: 0; width: min(280px, 82vw);
    transform: translateX(-100%); transition: transform .2s; box-shadow: 4px 0 24px var(--c-shadow);
  }
  .side.open { transform: none; }
  .scrim { display: block; position: absolute; inset: 0; z-index: 25; background: var(--c-overlay); }
}
</style>
