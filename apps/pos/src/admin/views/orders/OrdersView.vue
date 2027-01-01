<script setup>
// Manager's order history: look up any order, remove a wrong item, cancel an order, reprint a bill.
// Every void / cancel / reprint asks for a reason (or leaves a trail) and is recorded with the person.
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'
import { lineQty } from '@shared/api/weight'
import Modal from '@shared/ui/Modal.vue'
import BillPreview80mm from '@shared/ui/BillPreview80mm.vue'

const auth = useAuth()
const toast = useToast()

const ist = () => new Date(Date.now() + 5.5 * 3600 * 1000).toISOString().slice(0, 10)
const from = ref(ist())
const to = ref(ist())
const status = ref('')
const q = ref('')
const rows = ref([])
const loading = ref(true)
const open = ref(null)       // order detail
const reason = ref(null)     // { kind: 'item'|'cancel', itemId?, text }
const receipt = ref(null)
const busy = ref(false)

async function load() {
  loading.value = true
  try {
    const p = new URLSearchParams({ from: from.value, to: to.value, status: status.value, q: q.value })
    rows.value = await api('/orders?' + p)
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

async function show(r) {
  try { open.value = await api(`/orders/${r.id}`) } catch (e) { toast.error(e.message) }
}
const running = (o) => o && ['open', 'billed'].includes(o.status)

async function submitReason() {
  const r = reason.value
  busy.value = true
  try {
    if (r.kind === 'item') open.value = await api(`/orders/${open.value.id}/items/${r.itemId}/void`, { method: 'POST', body: { reason: r.text } })
    else { await api(`/orders/${open.value.id}/cancel`, { method: 'POST', body: { reason: r.text } }); open.value = null }
    reason.value = null
    toast.ok(r.kind === 'item' ? 'Item removed' : 'Order cancelled')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function reprint(o) {
  try { receipt.value = await api(`/bills/${o.bill.id}?reprint=1`) } catch (e) { toast.error(e.message) }
}

const badge = { open: '', billed: 'solid', paid: '', cancelled: 'off' }
const time = (iso) => new Date(iso).toLocaleString('en-IN', { dateStyle: 'short', timeStyle: 'short' })
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Orders</h1></div>

    <div class="card pad filters">
      <label class="field"><span class="label">From</span><input class="input" type="date" v-model="from" /></label>
      <label class="field"><span class="label">To</span><input class="input" type="date" v-model="to" /></label>
      <label class="field"><span class="label">Status</span>
        <select class="input" v-model="status"><option value="">All</option><option value="open">Running</option><option value="billed">Billed</option><option value="paid">Paid</option><option value="cancelled">Cancelled</option></select>
      </label>
      <label class="field"><span class="label">Search</span><input class="input" v-model="q" placeholder="Invoice or table" @keyup.enter="load" /></label>
      <button class="btn" @click="load">Show</button>
    </div>

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <p v-else-if="!rows.length" class="empty">No orders for this selection.</p>
      <div v-else class="list">
        <button v-for="r in rows" :key="r.id" class="list-row rowbtn" @click="show(r)">
          <div class="grow">
            <div class="title">{{ r.label }} <span class="muted small">· {{ r.items }} items</span></div>
            <div class="small muted">{{ time(r.created_at) }} · {{ r.created_by || r.source }}<span v-if="r.invoice_no"> · {{ r.invoice_no }}</span></div>
          </div>
          <span class="badge" :class="badge[r.status]">{{ r.status === 'open' ? 'running' : r.status }}</span>
          <div class="bold">{{ formatINR(r.total) }}</div>
        </button>
      </div>
    </div>

    <Modal v-if="open" :title="open.label" wide @close="open = null">
      <div class="stack">
        <div class="row wrap">
          <span class="badge" :class="badge[open.status]">{{ open.status === 'open' ? 'running' : open.status }}</span>
          <span class="muted small">{{ time(open.created_at) }}</span>
          <span v-if="open.bill" class="badge">{{ open.bill.invoice_no }}</span>
        </div>

        <div v-for="k in open.kots" :key="k.id" class="kot">
          <div class="row"><strong class="grow">KOT #{{ k.no }}</strong><span class="badge off">{{ k.status.replace('_', ' ') }}</span></div>
          <div v-for="it in k.items" :key="it.id" class="row it" :class="{ void: it.status === 'void' }">
            <span class="grow">{{ lineQty(it) }} {{ it.name }}<span v-if="it.note" class="muted"> ({{ it.note }})</span>
              <span v-if="it.status === 'void'" class="small"> — removed: {{ it.void_reason }}</span></span>
            <span>{{ formatINR(it.unit_price * it.qty) }}</span>
            <button v-if="running(open) && it.status === 'active' && auth.can('order.void')" class="btn btn-ghost btn-sm" @click="reason = { kind: 'item', itemId: it.id, text: '' }">Remove</button>
          </div>
        </div>

        <div class="row bold"><span class="grow">Items total (before tax)</span><span>{{ formatINR(open.subtotal) }}</span></div>
        <div v-if="open.bill" class="row bold"><span class="grow">Bill total</span><span>{{ formatINR(open.bill.grand_total) }} ({{ open.bill.status }})</span></div>
      </div>
      <template #footer>
        <button v-if="open.bill && auth.can('bill.reprint')" class="btn btn-outline" @click="reprint(open)">Reprint bill</button>
        <button v-if="running(open) && auth.can('order.void')" class="btn btn-outline" @click="reason = { kind: 'cancel', text: '' }">Cancel order</button>
        <button class="btn" @click="open = null">Close</button>
      </template>
    </Modal>

    <Modal v-if="reason" :title="reason.kind === 'item' ? 'Remove this item' : 'Cancel this order'" @close="reason = null">
      <form id="reasonform" class="stack" @submit.prevent="submitReason">
        <label class="field"><span class="label">Reason (required)</span>
          <input class="input" v-model="reason.text" maxlength="200" minlength="3" required autofocus placeholder="e.g. customer changed mind" />
        </label>
        <p class="hint">This is saved with your name in the audit log.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="reason = null">Back</button><button class="btn" form="reasonform" :disabled="busy">Confirm</button></template>
    </Modal>

    <BillPreview80mm v-if="receipt" :detail="receipt" @close="receipt = null" />
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: repeat(4, 1fr) auto; gap: 12px; align-items: end; }
.filters > * { min-width: 0; }
.rowbtn { width: 100%; background: transparent; border: 0; border-bottom: 1px solid var(--c-border); text-align: left; cursor: pointer; }
.kot { border: 1px solid var(--c-border); border-radius: 10px; padding: 8px 10px; display: flex; flex-direction: column; gap: 4px; }
.it { font-size: 14px; }
.void { text-decoration: line-through; color: var(--c-text-faint); }
@media (max-width: 760px) { .filters { grid-template-columns: 1fr 1fr; } .filters .btn { grid-column: 1 / -1; } }
</style>
