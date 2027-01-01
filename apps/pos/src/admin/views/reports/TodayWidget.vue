<script setup>
// Dashboard widget: today's sales at a glance. Shows nothing for users without report.view.
// Usage (integrator): import TodayWidget from '@/admin/views/reports/TodayWidget.vue' and place <TodayWidget /> in the dashboard.
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { money, num, methodLabel } from './reportUtil'

const auth = useAuth()
const d = ref(null)
const error = ref('')
const loading = ref(false)

async function load() {
  loading.value = true
  error.value = ''
  try { d.value = await api('/reports/today') } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(() => { if (auth.can('report.view')) load() })
</script>

<template>
  <div v-if="auth.can('report.view')" class="card pad stack">
    <div class="row wrap">
      <h3>Today</h3><span class="spacer" />
      <button class="btn btn-outline btn-sm" :disabled="loading" @click="load">Refresh</button>
      <router-link to="/reports" class="btn btn-sm">All reports</router-link>
    </div>
    <p v-if="error" class="error-text">{{ error }}</p>
    <p v-else-if="!d" class="muted">Loading...</p>
    <template v-else>
      <div class="nums">
        <div><div class="small muted">Sales</div><div class="big">{{ money(d.sales) }}</div></div>
        <div><div class="small muted">Bills</div><div class="big">{{ num(d.bills) }}</div></div>
        <div><div class="small muted">Average bill</div><div class="big">{{ money(d.average_bill) }}</div></div>
        <div><div class="small muted">Open orders</div><div class="big">{{ num(d.open_orders) }}</div></div>
      </div>
      <div class="split">
        <div>
          <div class="small bold">Top items</div>
          <p v-if="!d.top_items.length" class="muted small">No sales yet today.</p>
          <div v-for="i in d.top_items" :key="i.item_id" class="row small"><span class="grow">{{ i.item }}</span><span class="spacer" /><span>{{ i.qty }} sold</span></div>
        </div>
        <div>
          <div class="small bold">Payments</div>
          <div v-for="p in d.payments" :key="p.method" class="row small"><span>{{ methodLabel(p.method) }}</span><span class="spacer" /><span>{{ money(p.amount) }}</span></div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.nums { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 12px; }
.big { font-size: 20px; font-weight: 800; overflow-wrap: anywhere; }
.split { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 16px; }
.grow { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
</style>
