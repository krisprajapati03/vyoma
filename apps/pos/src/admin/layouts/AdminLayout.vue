<script setup>
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useAuth } from '@/stores/auth'
import HeaderControls from '@shared/ui/HeaderControls.vue'
import AlertBell from '@/admin/components/AlertBell.vue'
import { moduleNav } from '@/admin/modules'

const auth = useAuth()
const route = useRoute()
const open = ref(false)
const bell = ref(null)

// the menu only lists pages this user is allowed to open
const base = [
  { to: '/', label: 'Dashboard', exact: true },
  { to: '/categories', label: 'Categories', perm: 'menu.manage', group: 'Setup' },
  { to: '/items', label: 'Menu items', perm: 'menu.manage', group: 'Setup' },
  { to: '/addons', label: 'Add-ons', perm: 'menu.manage', group: 'Setup' },
  { to: '/tables', label: 'Tables', perm: 'table.manage', group: 'Setup' },
  { to: '/staff', label: 'Staff', perm: 'staff.manage', group: 'Setup' },
  { to: '/settings', label: 'Outlet & GST', perm: 'settings.manage', group: 'Setup' },
]
// module menus (orders, inventory, hr, reports) come from src/modules/*.js
const nav = [...base, ...moduleNav]
const links = computed(() => {
  const order = [undefined, 'Operations', 'Setup', 'Back office', 'Insights']
  const rank = (g) => { const i = order.indexOf(g); return i < 0 ? order.length : i }
  return nav.filter((n) => !n.perm || auth.can(n.perm)).map((n, i) => ({ n, i })).sort((x, y) => rank(x.n.group) - rank(y.n.group) || x.i - y.i).map((x) => x.n)
})
const isActive = (l) => (l.exact ? route.path === l.to : route.path === l.to || route.path.startsWith(l.to + '/'))
watch(() => route.path, () => { open.value = false })
</script>

<template>
  <div class="shell admin-shell">
    <header class="top">
      <button class="btn btn-ghost burger" aria-label="Menu" @click="open = !open">☰</button>
      <strong class="brand">Vyoma Admin</strong>
      <span class="spacer" />
      <HeaderControls @before-logout="bell?.forget()"><AlertBell ref="bell" /></HeaderControls>
    </header>

    <div class="body">
      <div v-if="open" class="scrim" @click="open = false" />
      <aside class="side" :class="{ open }">
        <template v-for="(l, i) in links" :key="l.to"><div v-if="l.group && l.group !== links[i - 1]?.group" class="grp">{{ l.group }}</div><router-link :to="l.to" class="nav" :class="{ on: isActive(l) }">{{ l.label }}</router-link></template>
      </aside>
      <main class="main"><router-view /></main>
    </div>
  </div>
</template>

<style scoped>
.shell { height: 100dvh; display: flex; flex-direction: column; }
.top {
  display: flex; align-items: center; gap: 10px; padding: 8px 14px; min-height: 52px;
  background: var(--c-surface); border-bottom: 1px solid var(--c-border); z-index: 20;
}
.brand { font-size: 16px; white-space: nowrap; }
.burger { display: none; font-size: 20px; padding: 4px 10px; }
.body { flex: 1; min-height: 0; display: flex; position: relative; }
.side {
  width: 220px; flex-shrink: 0; padding: 12px; display: flex; flex-direction: column; gap: 4px;
  background: var(--c-surface); border-right: 1px solid var(--c-border); overflow: auto;
}
.grp { margin: 10px 12px 2px; font-size: 11px; font-weight: 700; letter-spacing: .6px; text-transform: uppercase; color: var(--c-text-faint); }
.nav { padding: 10px 12px; border-radius: 10px; text-decoration: none; font-weight: 600; color: var(--c-text-muted); }
.nav:hover { background: var(--c-hover); color: var(--c-text); }
.nav.on { background: var(--c-active); color: var(--c-on-active); }
.main { flex: 1; min-width: 0; overflow: auto; padding-bottom: env(safe-area-inset-bottom); }
.scrim { display: none; }

@media (max-width: 860px) {
  .burger { display: inline-flex; }
  .side {
    position: absolute; z-index: 30; top: 0; bottom: 0; left: 0; width: min(280px, 82vw);
    transform: translateX(-100%); transition: transform .2s, box-shadow .2s, visibility .2s; box-shadow: none; visibility: hidden;
  }
  .side.open { transform: none; box-shadow: 4px 0 24px var(--c-shadow); visibility: visible; }
  .scrim { display: block; position: absolute; inset: 0; z-index: 25; background: var(--c-overlay); }
}
</style>

<style>
/* Compact phone mode for the whole Admin app: smaller spacing and type, one-line rows, more on one screen */
@media (max-width: 640px) {
  .admin-shell { font-size: 13px; }
  .admin-shell .top { min-height: 44px; padding: 4px 8px; gap: 6px; }
  .admin-shell .top .btn-sm { min-height: 30px; }
  .admin-shell .top > * { flex-shrink: 0; }
  .admin-shell .top > .hc, .admin-shell .top .hc { flex-shrink: 1; min-width: 0; }
  .admin-shell .page { padding: 8px; gap: 8px; }
  .admin-shell h1 { font-size: 18px; }
  .admin-shell h2 { font-size: 15px; }
  .admin-shell h3 { font-size: 14px; }
  .admin-shell .page-head { gap: 6px; }
  .admin-shell .btn { min-height: 34px; padding: 5px 12px; font-size: 13px; border-radius: 8px; }
  .admin-shell .btn-sm { min-height: 28px; padding: 3px 9px; font-size: 12px; }
  .admin-shell .btn-lg { min-height: 40px; padding: 8px 16px; font-size: 14px; }
  .admin-shell .input, .admin-shell select.input { min-height: 36px; padding: 5px 10px; border-radius: 8px; }
  .admin-shell textarea.input { min-height: 56px; }
  .admin-shell .field { gap: 3px; }
  .admin-shell .field > .label, .admin-shell .label { font-size: 12px; }
  .admin-shell .form-grid { gap: 8px; grid-template-columns: 1fr 1fr; } /* short fields sit two per row; .full fields stay wide */
  .admin-shell .stack { gap: 8px; }
  .admin-shell .pad { padding: 10px; }
  .admin-shell .card { border-radius: 10px; }
  .admin-shell .empty { padding: 16px 12px; }
  .admin-shell .badge { padding: 1px 7px; font-size: 11px; }
  .admin-shell .switch { width: 36px; height: 22px; }
  .admin-shell .switch span::after { width: 16px; height: 16px; }
  .admin-shell .switch input:checked + span::after { transform: translateX(14px); }

  /* rows: ONE line - the text column shrinks and cuts with "..." instead of pushing the buttons to a second line */
  .admin-shell .list-row { padding: 6px 10px; gap: 8px; flex-wrap: nowrap !important; }
  .admin-shell .list-row .grow { min-width: 0; flex: 1 1 0; }
  .admin-shell .list-row .title,
  .admin-shell .list-row .grow > .small,
  .admin-shell .list-row .grow > .muted { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .admin-shell .list-row .actions { width: auto !important; gap: 4px; }
  .admin-shell .list-row .right { flex-shrink: 0; white-space: nowrap; }
  .admin-shell .list-head { padding: 6px 10px; }

  .admin-shell .chips { gap: 6px; }
  .admin-shell .chip { min-height: 30px; padding: 3px 11px; font-size: 13px; }

  /* dialogs */
  .admin-shell .sheet { max-height: 94dvh; }
  .admin-shell .sheet .head { padding: 8px 12px; }
  .admin-shell .sheet .body { padding: 10px 12px; }
  .admin-shell .sheet .foot { padding: 8px 12px calc(8px + env(safe-area-inset-bottom)); gap: 6px; }

  /* side menu */
  .admin-shell .nav { padding: 8px 10px; }
  .admin-shell .grp { margin: 6px 10px 0; }
}
</style>
