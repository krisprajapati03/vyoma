<script setup>
import { ref, onMounted, watch } from 'vue'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import SubActions from '@/components/SubActions.vue'
import { label, fmtDate, daysText } from '@/lib/format'

const rows = ref([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const status = ref('')
const expiring = ref('')

let timer
watch([q, status, expiring], () => { clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams()
    if (q.value.trim()) p.set('q', q.value.trim())
    if (status.value) p.set('status', status.value)
    if (expiring.value) p.set('expiring_days', expiring.value)
    rows.value = await api('/crm/subscriptions?' + p)
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Subscriptions</h1><button class="btn btn-outline btn-sm" :disabled="loading" @click="load">Refresh</button></div>

    <div class="card pad filters">
      <input v-model="q" class="input" type="search" placeholder="Search restaurant" />
      <select v-model="status" class="input" aria-label="Status">
        <option value="">Any status</option><option value="trial">Trial</option><option value="active">Active</option>
        <option value="expired">Expired</option><option value="cancelled">Cancelled</option><option value="none">No plan</option>
      </select>
      <select v-model="expiring" class="input" aria-label="Expiring">
        <option value="">Any end date</option><option value="7">Ending in 7 days</option><option value="14">Ending in 14 days</option><option value="30">Ending in 30 days</option>
      </select>
    </div>

    <div class="card">
      <p v-if="loading && !rows.length" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!rows.length" class="empty">Nothing matches these filters.</p>
      <div v-else class="list">
        <div v-for="r in rows" :key="r.brand_id" class="list-row col">
          <div class="top">
            <div class="grow">
              <router-link :to="'/brands/' + r.brand_id" class="title name">{{ r.brand }}</router-link>
              <div class="small muted">
                <template v-if="r.subscription_id">{{ r.plan }} · {{ label(r.billing_cycle) }} · {{ formatINR(r.price) }} + GST</template>
                <template v-else>No plan assigned</template>
              </div>
              <div v-if="r.ends_at" class="small faint">{{ r.status === 'cancelled' ? 'Cancelled, was valid until' : 'Until' }} {{ fmtDate(r.ends_at) }} ({{ daysText(r.days_left) }})</div>
            </div>
            <div class="right">
              <span class="badge" :class="{ solid: r.status === 'active', off: r.status === 'expired' || r.status === 'cancelled' || r.status === 'none' }">{{ r.status === 'none' ? 'No plan' : label(r.status) }}</span>
              <div v-if="!r.brand_active" class="small bold">Restaurant suspended</div>
            </div>
          </div>
          <SubActions :brand-id="r.brand_id" :brand-name="r.brand" :sub-id="r.subscription_id || undefined" :status="r.status" :cycle="r.billing_cycle" :ends-at="r.ends_at" :extra-users="r.extra_users || 0" small @changed="load" />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1fr 190px 190px; gap: 10px; }
.col { flex-direction: column; align-items: stretch; gap: 8px; }
.top { display: flex; gap: 12px; align-items: flex-start; }
.name { text-decoration: none; display: block; }
.name:hover { text-decoration: underline; }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
