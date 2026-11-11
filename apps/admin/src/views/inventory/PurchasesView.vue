<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR, toPaise } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { num, today } from './util'

const toast = useToast()
const rows = ref([])
const materials = ref([])
const suppliers = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const form = ref(null)
const detail = ref(null)
const cancelling = ref(null)
const quick = ref(null) // supplier quick-add name

async function load() {
  loading.value = true
  error.value = ''
  try { rows.value = await api('/stock/purchases') } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

async function openNew() {
  try { ;[materials.value, suppliers.value] = await Promise.all([api('/stock/materials'), api('/stock/suppliers')]) }
  catch (e) { toast.error(e.message); return }
  if (!materials.value.length) { toast.error('Add materials in Stock first'); return }
  form.value = { supplier_id: '', invoice_no: '', purchase_date: today(), note: '', payment_status: 'paid', lines: [blank()] }
}
const blank = () => ({ material_id: '', quantity: '', cost: '' })
const unitOf = (id) => materials.value.find((m) => m.id === id)?.unit || ''
const lineTotal = (l) => Math.round((Number(l.quantity) || 0) * toPaise(l.cost || 0))
const total = computed(() => (form.value ? form.value.lines.reduce((s, l) => s + lineTotal(l), 0) : 0))
function pickMaterial(l) {
  const m = materials.value.find((x) => x.id === l.material_id)
  if (m && !l.cost && m.cost_per_unit) l.cost = String(m.cost_per_unit / 100)
}

async function addSupplier() {
  const name = quick.value.trim()
  if (!name) return
  busy.value = true
  try {
    const r = await api('/stock/suppliers', { method: 'POST', body: { name } })
    suppliers.value = await api('/stock/suppliers')
    form.value.supplier_id = r.id
    quick.value = null
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function save() {
  const f = form.value
  const body = {
    supplier_id: f.supplier_id, invoice_no: f.invoice_no, purchase_date: f.purchase_date, note: f.note, payment_status: f.payment_status,
    lines: f.lines.map((l) => ({ material_id: l.material_id, quantity: Number(l.quantity), unit_cost: toPaise(l.cost || 0) })),
  }
  busy.value = true
  try { await api('/stock/purchases', { method: 'POST', body }); toast.ok('Purchase saved, stock updated'); form.value = null; await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function open(p) {
  try { detail.value = await api(`/stock/purchases/${p.id}`) } catch (e) { toast.error(e.message) }
}
async function confirmCancel() {
  busy.value = true
  try { await api(`/stock/purchases/${cancelling.value.id}/cancel`, { method: 'POST' }); toast.ok('Purchase cancelled, stock reversed'); cancelling.value = null; detail.value = null; await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Purchases</h1>
      <button class="btn" @click="openNew">+ New purchase</button>
    </div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><p class="error-text">{{ error }}</p><button class="btn btn-outline" @click="load">Try again</button></div>
    <div v-else-if="!rows.length" class="card empty">No purchases yet. Record what you buy and your stock updates by itself.</div>
    <div v-else class="card">
      <div v-for="p in rows" :key="p.id" class="list-row click" @click="open(p)">
        <div class="grow">
          <div class="title">{{ p.supplier_name || 'No supplier' }} <span v-if="p.invoice_no" class="muted">· {{ p.invoice_no }}</span>
            <span v-if="p.status === 'cancelled'" class="badge off">Cancelled</span></div>
          <div class="small muted">{{ p.purchase_date }} · {{ p.line_count }} item{{ p.line_count === 1 ? '' : 's' }} · {{ p.payment_status }}</div>
        </div>
        <div class="bold">{{ formatINR(p.total) }}</div>
      </div>
    </div>

    <Modal v-if="form" title="New purchase" wide @close="form = null">
      <form class="stack" id="purform" @submit.prevent="save">
        <div class="form-grid">
          <div class="field"><span class="label">Supplier</span>
            <div class="row">
              <select class="input" v-model="form.supplier_id"><option value="">No supplier</option><option v-for="s in suppliers" :key="s.id" :value="s.id">{{ s.name }}</option></select>
              <button type="button" class="btn btn-outline btn-sm" @click="quick = ''">+ New</button>
            </div>
            <div v-if="quick !== null" class="row" style="margin-top:6px">
              <input class="input" v-model="quick" maxlength="80" placeholder="Supplier name" @keydown.enter.prevent="addSupplier" />
              <button type="button" class="btn btn-sm" :disabled="busy" @click="addSupplier">Add</button>
              <button type="button" class="btn btn-ghost btn-sm" @click="quick = null">Cancel</button>
            </div>
          </div>
          <label class="field"><span class="label">Invoice no.</span><input class="input" v-model="form.invoice_no" maxlength="40" /></label>
          <label class="field"><span class="label">Date</span><input class="input" type="date" v-model="form.purchase_date" required /></label>
          <label class="field"><span class="label">Payment</span>
            <select class="input" v-model="form.payment_status"><option value="paid">Paid</option><option value="unpaid">Unpaid</option><option value="partial">Part paid</option></select>
          </label>
        </div>

        <div class="stack">
          <div class="bold">Items bought</div>
          <div v-for="(l, i) in form.lines" :key="i" class="line">
            <select class="input lm" v-model="l.material_id" required @change="pickMaterial(l)">
              <option value="" disabled>Choose material</option>
              <option v-for="m in materials" :key="m.id" :value="m.id">{{ m.name }} ({{ m.unit }})</option>
            </select>
            <input class="input lq" type="number" min="0.001" step="0.001" inputmode="decimal" v-model="l.quantity" required :placeholder="'Qty ' + unitOf(l.material_id)" />
            <input class="input lc" type="number" min="0" step="0.01" inputmode="decimal" v-model="l.cost" required :placeholder="'Rs per ' + (unitOf(l.material_id) || 'unit')" />
            <div class="lt small">{{ formatINR(lineTotal(l)) }}</div>
            <button type="button" class="btn btn-ghost btn-sm" aria-label="Remove line" :disabled="form.lines.length === 1" @click="form.lines.splice(i, 1)">✕</button>
          </div>
          <div><button type="button" class="btn btn-outline btn-sm" @click="form.lines.push(blank())">+ Add item</button></div>
        </div>
        <label class="field"><span class="label">Note</span><input class="input" v-model="form.note" maxlength="300" /></label>
        <div class="bold right">Total {{ formatINR(total) }}</div>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="purform" :disabled="busy">Save purchase</button></template>
    </Modal>

    <Modal v-if="detail" :title="`Purchase ${detail.invoice_no || ''}`" @close="detail = null">
      <div class="stack">
        <div class="small muted">{{ detail.purchase_date }} · {{ detail.supplier_name || 'No supplier' }} · {{ detail.payment_status }} · by {{ detail.created_by || '-' }}</div>
        <p v-if="detail.status === 'cancelled'" class="bold">This purchase was cancelled. Its stock was reversed.</p>
        <div class="card">
          <div v-for="l in detail.lines" :key="l.material_id" class="list-row">
            <div class="grow"><div class="title">{{ l.material_name }}</div>
              <div class="small muted">{{ num(l.quantity) }} {{ l.unit }} at {{ formatINR(l.unit_cost) }}</div></div>
            <div class="bold">{{ formatINR(l.line_total) }}</div>
          </div>
        </div>
        <div class="bold right">Total {{ formatINR(detail.total) }}</div>
        <p v-if="detail.note" class="small muted">{{ detail.note }}</p>
      </div>
      <template #footer>
        <button class="btn btn-outline" @click="detail = null">Close</button>
        <button v-if="detail.status === 'active'" class="btn btn-ghost" @click="cancelling = detail">Cancel purchase</button>
      </template>
    </Modal>

    <ConfirmModal v-if="cancelling" title="Cancel purchase" message="The stock added by this purchase will be taken back. Continue?"
      confirm-text="Cancel purchase" :busy="busy" @confirm="confirmCancel" @close="cancelling = null" />
  </div>
</template>

<style scoped>
.click { cursor: pointer; }
.line { display: grid; grid-template-columns: 2fr 1fr 1fr auto auto; gap: 8px; align-items: center; }
.lt { min-width: 80px; text-align: right; }
@media (max-width: 700px) {
  .line { grid-template-columns: 1fr 1fr; padding-bottom: 10px; border-bottom: 1px solid var(--c-border); }
  .line .lm { grid-column: 1 / -1; }
}
</style>
