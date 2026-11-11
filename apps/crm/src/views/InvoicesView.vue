<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR, toPaise } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import { label, fmtDate } from '@/lib/format'

const route = useRoute()
const router = useRouter()
const auth = useAuth()
const toast = useToast()

const rows = ref([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const status = ref('')
const brand = ref(route.query.brand || '')
const busy = ref(false)

let timer
watch([q, status], () => { clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams()
    if (q.value.trim()) p.set('q', q.value.trim())
    if (status.value) p.set('status', status.value)
    if (brand.value) p.set('brand_id', brand.value)
    rows.value = await api('/crm/invoices?' + p)
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)
const clearBrand = () => { brand.value = ''; router.replace('/invoices'); load() }

const totals = computed(() => {
  const due = rows.value.filter((r) => r.status === 'unpaid').reduce((a, r) => a + r.total - r.paid, 0)
  return { due }
})

// ----- new invoice (from a subscription, or one-off for a restaurant)
const form = ref(null)
const subs = ref([])
async function openNew() {
  try { subs.value = (await api('/crm/subscriptions')).filter((s) => s.subscription_id) } catch (e) { toast.error(e.message); return }
  form.value = { kind: 'sub', subscription_id: subs.value[0]?.subscription_id || '', description: '', amount: '' }
}
async function create() {
  const f = form.value
  busy.value = true
  try {
    const body = { subscription_id: f.subscription_id, description: f.description }
    if (f.amount !== '') body.amount = toPaise(f.amount)
    const res = await api('/crm/invoices', { method: 'POST', body })
    toast.ok('Invoice ' + res.invoice_no + ' created')
    router.push('/invoices/' + res.id)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Invoices</h1>
      <button v-if="auth.can('invoices.write')" class="btn" @click="openNew">+ New invoice</button>
    </div>

    <div class="card pad stack">
      <div class="filters">
        <input v-model="q" class="input" type="search" placeholder="Search invoice number or restaurant" />
        <select v-model="status" class="input" aria-label="Status">
          <option value="">Any status</option><option value="unpaid">Unpaid</option><option value="overdue">Overdue</option><option value="paid">Paid</option><option value="void">Void</option>
        </select>
      </div>
      <p v-if="brand" class="small">Showing one restaurant only. <button class="btn btn-ghost btn-sm" @click="clearBrand">Show all</button></p>
      <p class="muted small">Amount due on the list below: <b>{{ formatINR(totals.due) }}</b></p>
    </div>

    <div class="card">
      <p v-if="loading && !rows.length" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!rows.length" class="empty">No invoices found.</p>
      <div v-else class="list">
        <router-link v-for="r in rows" :key="r.id" :to="'/invoices/' + r.id" class="list-row rowlink">
          <div class="grow">
            <div class="title">{{ r.invoice_no }} <span class="muted small">· {{ r.brand }}</span></div>
            <div class="small muted">{{ r.description }}</div>
            <div class="small faint">Issued {{ fmtDate(r.issued_on) }} · due {{ fmtDate(r.due_on) }}</div>
          </div>
          <div class="right">
            <div class="bold">{{ formatINR(r.total) }}</div>
            <span class="badge" :class="{ solid: r.status === 'paid', off: r.status === 'void' }">{{ r.overdue ? 'Overdue' : label(r.status) }}</span>
            <div v-if="r.status === 'unpaid' && r.paid > 0" class="small muted">paid {{ formatINR(r.paid) }}</div>
          </div>
        </router-link>
      </div>
    </div>

    <Modal v-if="form" title="New invoice" @close="form = null">
      <form id="invform" class="stack" @submit.prevent="create">
        <label class="field"><span class="label">Subscription</span>
          <select v-model="form.subscription_id" class="input" required>
            <option v-for="s in subs" :key="s.subscription_id" :value="s.subscription_id">{{ s.brand }} - {{ s.plan }} ({{ label(s.billing_cycle) }}, {{ label(s.status) }})</option>
          </select>
        </label>
        <label class="field"><span class="label">Amount before GST in Rs (empty = plan price)</span><input v-model="form.amount" class="input" type="number" min="0" step="0.01" inputmode="decimal" /></label>
        <label class="field"><span class="label">Description (optional)</span><input v-model="form.description" class="input" maxlength="200" /></label>
        <p class="hint">GST at 18% is added as a separate line. Paying the invoice in full adds one billing cycle to the subscription.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="invform" :disabled="busy || !form.subscription_id">Create</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1fr 200px; gap: 10px; }
.rowlink { text-decoration: none; }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
