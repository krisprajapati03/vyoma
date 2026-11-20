<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'

const auth = useAuth()
const s = ref(null)
const error = ref('')

onMounted(async () => {
  try { s.value = await api('/setup/status') } catch (e) { error.value = e.message }
})

const steps = computed(() => !s.value ? [] : [
  { n: 1, title: 'Outlet profile, GST and UPI', text: 'Add your GSTIN, tax mode and UPI ID so bills are correct and the payment QR prints.', done: s.value.has_upi, to: '/settings', perm: 'settings.manage', action: 'Open settings' },
  { n: 2, title: 'Categories', text: 'Create menu groups like Starters, Main Course, Beverages.', done: s.value.categories > 0, count: s.value.categories, to: '/categories', perm: 'menu.manage', action: 'Add categories' },
  { n: 3, title: 'Menu items', text: 'Add dishes with price. Waiters and cashiers can only sell what you add here.', done: s.value.items > 0, count: s.value.items, to: '/items', perm: 'menu.manage', action: 'Add items' },
  { n: 4, title: 'Tables', text: 'Add your tables. Staff always pick a table first, then take the order.', done: s.value.tables > 0, count: s.value.tables, to: '/tables', perm: 'table.manage', action: 'Add tables' },
  { n: 5, title: 'Staff', text: 'Create logins for managers, cashiers, waiters and kitchen.', done: s.value.staff > 1, count: s.value.staff, to: '/staff', perm: 'staff.manage', action: 'Add staff' },
])
const doneCount = computed(() => steps.value.filter((x) => x.done).length)
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Dashboard</h1></div>
    <p v-if="error" class="error-text">{{ error }}</p>

    <template v-if="s">
      <div class="card pad stack banner" :class="{ ready: s.ready_for_orders }">
        <h2>{{ s.ready_for_orders ? 'Ready for orders' : 'Finish setup to start taking orders' }}</h2>
        <p class="muted">
          {{ s.ready_for_orders
            ? 'Waiters and cashiers can now pick a table and take orders.'
            : 'Waiters and cashiers cannot take orders until you add at least one category, one item and one table.' }}
        </p>
        <div class="bar"><div class="fill" :style="{ width: (doneCount / steps.length * 100) + '%' }" /></div>
        <span class="small muted">{{ doneCount }} of {{ steps.length }} steps done</span>
      </div>

      <div class="steps">
        <div v-for="st in steps" :key="st.n" class="card pad step">
          <div class="num" :class="{ done: st.done }">{{ st.done ? '✓' : st.n }}</div>
          <div class="grow">
            <div class="row wrap">
              <h3>{{ st.title }}</h3>
              <span v-if="st.count != null" class="badge">{{ st.count }}</span>
            </div>
            <p class="muted small">{{ st.text }}</p>
          </div>
          <router-link v-if="auth.can(st.perm)" :to="st.to" class="btn btn-sm" :class="{ 'btn-outline': st.done }">
            {{ st.done ? 'Manage' : st.action }}
          </router-link>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.banner.ready { border-color: var(--c-primary); }
.bar { height: 8px; border-radius: 99px; background: var(--c-secondary); overflow: hidden; }
.fill { height: 100%; background: var(--c-primary); transition: width .3s; }
.steps { display: flex; flex-direction: column; gap: 10px; }
.step { display: flex; align-items: center; gap: 14px; }
.step .grow { flex: 1; min-width: 0; }
.num {
  width: 34px; height: 34px; border-radius: 50%; display: grid; place-items: center; font-weight: 800; flex-shrink: 0;
  border: 2px solid var(--c-border-strong); color: var(--c-text-muted);
}
.num.done { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
/* phone: number, text and button stay on one row; the hint is cut to 2 lines */
@media (max-width: 560px) {
  .steps { gap: 6px; }
  .step { gap: 8px; }
  .num { width: 26px; height: 26px; font-size: 13px; border-width: 1.5px; }
  .step .small { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
}
</style>
