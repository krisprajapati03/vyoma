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
const reason = ref(null)     // { kind: 'item'|'cancel'|'delete_bill', itemId?, text }
const receipt = ref(null)
const busy = ref(false)

// ----- bill numbering (backfill): preview the renumbering, then run it
const resequence = ref(null) // { loading, plan: [...] } while the panel is open
async function openResequence() {
  resequence.value = { loading: true, plan: [] }
  try { resequence.value = { loading: false, plan: await api('/bills/resequence/preview') } }
  catch (e) { toast.error(e.message); resequence.value = null }
}
async function runResequence() {
  busy.value = true
  try {
    const res = await api('/bills/resequence/run', { method: 'POST' })
    resequence.value = { loading: false, plan: res.bills }
    toast.ok(res.renumbered ? `${res.renumbered} of ${res.bills_count} bill(s) renumbered` : 'Already in order, nothing to renumber')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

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
    else if (r.kind === 'delete_bill') { await api(`/bills/${open.value.bill.id}`, { method: 'DELETE', body: { reason: r.text } }); open.value = null }
    else { await api(`/orders/${open.value.id}/cancel`, { method: 'POST', body: { reason: r.text } }); open.value = null }
    reason.value = null
    toast.ok(r.kind === 'item' ? 'Item removed' : r.kind === 'delete_bill' ? 'Bill deleted' : 'Order cancelled')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const canDeleteBill = (o) => o?.bill && !o.bill.deleted && (o.status === 'billed' || o.status === 'paid') && auth.can('bill.delete')

async function reprint(o) {
  try { receipt.value = await api(`/bills/${o.bill.id}?reprint=1`) } catch (e) { toast.error(e.message) }
}

const badge = { open: '', billed: 'solid', paid: '', cancelled: 'off' }
const time = (iso) => new Date(iso).toLocaleString('en-IN', { dateStyle: 'short', timeStyle: 'short' })
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Orders</h1><button v-if="auth.can('bill.resequence')" class="btn btn-outline btn-sm" @click="openResequence">Bill numbering</button></div>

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
            <div class="small muted">{{ time(r.created_at) }} · {{ r.created_by || r.source }}<span v-if="r.invoice_no"> · {{ r.invoice_no }}</span><span v-if="r.bill_seq_no"> · bill #{{ r.bill_seq_no }}</span></div>
          </div>
          <span v-if="r.bill_deleted" class="badge off">bill deleted</span>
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
          <span v-if="open.bill?.bill_seq_no" class="badge">bill #{{ open.bill.bill_seq_no }}</span>
          <span v-if="open.bill?.deleted" class="badge off">bill deleted</span>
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
        <button v-if="canDeleteBill(open)" class="btn btn-outline" @click="reason = { kind: 'delete_bill', text: '' }">Delete bill</button>
        <button class="btn" @click="open = null">Close</button>
      </template>
    </Modal>

    <Modal v-if="reason" :title="reason.kind === 'item' ? 'Remove this item' : reason.kind === 'delete_bill' ? 'Delete this bill' : 'Cancel this order'" @close="reason = null">
      <form id="reasonform" class="stack" @submit.prevent="submitReason">
        <p v-if="reason.kind === 'delete_bill'" class="hint">The invoice number, amounts and payments are kept for the records; the bill just stops counting as a live bill and its number can be reclaimed by running backfill.</p>
        <label class="field"><span class="label">Reason (required)</span>
          <input class="input" v-model="reason.text" maxlength="200" minlength="3" required autofocus placeholder="e.g. customer changed mind" />
        </label>
        <p class="hint">This is saved with your name in the audit log.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="reason = null">Back</button><button class="btn" form="reasonform" :disabled="busy">Confirm</button></template>
    </Modal>

    <!-- bill numbering: preview the backfill, then run it -->
    <Modal v-if="resequence" title="Bill numbering (backfill)" wide @close="resequence = null">
      <div class="stack">
        <p class="muted small">This renumbers the restaurant's internal bill sequence so deleted bills leave no gap. The legal tax invoice number never changes.</p>
        <p v-if="resequence.loading" class="empty">Loading...</p>
        <p v-else-if="!resequence.plan.length" class="empty">No live bills to number yet.</p>
        <div v-else class="list">
          <div v-for="p in resequence.plan" :key="p.bill_id" class="list-row" :class="{ changed: p.changed }">
            <div class="grow">
              <div class="title">{{ p.invoice_no }}</div>
              <div class="small muted">{{ time(p.created_at) }} · {{ formatINR(p.grand_total) }}</div>
            </div>
            <div class="bold">{{ p.old_seq_no ?? '—' }} &rarr; {{ p.new_seq_no }}</div>
          </div>
        </div>
      </div>
      <template #footer>
        <button class="btn btn-outline" @click="resequence = null">Close</button>
        <button v-if="auth.can('bill.resequence') && resequence.plan?.some((p) => p.changed)" class="btn" :disabled="busy" @click="runResequence">Run backfill</button>
      </template>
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
.changed { border-left: 3px solid var(--c-primary); padding-left: 9px; }
@media (max-width: 760px) { .filters { grid-template-columns: 1fr 1fr; } .filters .btn { grid-column: 1 / -1; } }
</style>
