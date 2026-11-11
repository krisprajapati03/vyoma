<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { UNITS, displayChoices, qtyText, num } from './util'

const toast = useToast()
const rows = ref([])
const summary = ref(null)
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const search = ref('')
const lowOnly = ref(false)

const form = ref(null) // add / edit material
const waste = ref(null)
const adjust = ref(null)
const removing = ref(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const qs = new URLSearchParams()
    if (search.value.trim()) qs.set('q', search.value.trim())
    if (lowOnly.value) qs.set('low', '1')
    ;[rows.value, summary.value] = await Promise.all([api(`/stock/materials?${qs}`), api('/stock/valuation')])
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)
let t
const onSearch = () => { clearTimeout(t); t = setTimeout(load, 250) }

async function run(fn, okText) {
  busy.value = true
  try { await fn(); if (okText) toast.ok(okText); await load(); return true }
  catch (e) { toast.error(e.message); return false } finally { busy.value = false }
}

const openAdd = () => { form.value = { name: '', unit: 'kg', display_unit: '', min_stock: '', cost: '', opening_stock: '' } }
const openEdit = (m) => { form.value = { id: m.id, name: m.name, unit: m.unit, display_unit: m.display_unit, min_stock: m.min_stock, cost: toRupees(m.cost_per_unit), opening_stock: '' } }
const save = async () => {
  const f = form.value
  const body = { name: f.name, unit: f.unit, display_unit: displayChoices(f.unit).includes(f.display_unit) ? f.display_unit : '', min_stock: Number(f.min_stock) || 0, cost_per_unit: toPaise(f.cost || 0) }
  if (!f.id && f.opening_stock !== '') body.opening_stock = Number(f.opening_stock)
  if (await run(() => api(f.id ? `/stock/materials/${f.id}` : '/stock/materials', { method: f.id ? 'PUT' : 'POST', body }), 'Material saved')) form.value = null
}
const saveWaste = async () => {
  const f = waste.value
  if (await run(() => api(`/stock/materials/${f.m.id}/wastage`, { method: 'POST', body: { quantity: Number(f.quantity), reason: f.reason } }), 'Wastage recorded')) waste.value = null
}
const saveAdjust = async () => {
  const f = adjust.value
  if (await run(() => api(`/stock/materials/${f.m.id}/adjust`, { method: 'POST', body: { counted: Number(f.counted), reason: f.reason } }), 'Stock corrected')) adjust.value = null
}
const confirmRemove = async () => {
  await run(() => api(`/stock/materials/${removing.value.id}`, { method: 'DELETE' }), 'Material removed')
  removing.value = null
}

const lowCount = computed(() => summary.value?.low_stock || 0)
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Stock</h1>
      <button class="btn" @click="openAdd">+ Add material</button>
    </div>

    <div v-if="summary" class="stats">
      <div class="card pad"><div class="muted small">Stock value</div><div class="big">{{ formatINR(summary.total_value) }}</div></div>
      <div class="card pad"><div class="muted small">Materials</div><div class="big">{{ summary.materials }}</div></div>
      <div class="card pad"><div class="muted small">Low stock</div><div class="big">{{ lowCount }}</div></div>
      <div class="card pad" v-if="summary.negative_stock"><div class="muted small">Below zero</div><div class="big">{{ summary.negative_stock }}</div></div>
    </div>

    <div class="row wrap">
      <input class="input search" v-model="search" placeholder="Search materials..." @input="onSearch" />
      <label class="check"><input type="checkbox" v-model="lowOnly" @change="load" /> Low stock only</label>
    </div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><p class="error-text">{{ error }}</p><button class="btn btn-outline" @click="load">Try again</button></div>
    <div v-else-if="!rows.length" class="card empty">
      {{ search || lowOnly ? 'No materials match.' : 'No materials yet. Add flour, oil, paneer... anything you buy and use in dishes.' }}
    </div>
    <div v-else class="card">
      <div v-for="m in rows" :key="m.id" class="list-row mrow">
        <div class="grow">
          <div class="title">{{ m.name }}
            <span v-if="m.negative" class="badge solid">Below zero</span>
            <span v-else-if="m.low" class="badge solid">Low</span>
          </div>
          <div class="small muted">
            Min {{ qtyText(m.min_stock, m.unit, m.display_unit) }} · {{ formatINR(m.cost_per_unit) }} per {{ m.unit }} · worth {{ formatINR(m.value) }}
          </div>
        </div>
        <div class="qty bold">{{ qtyText(m.current_stock, m.unit, m.display_unit) }}</div>
        <div class="actions wrapact">
          <button class="btn btn-outline btn-sm" @click="waste = { m, quantity: '', reason: '' }">Wastage</button>
          <button class="btn btn-outline btn-sm" @click="adjust = { m, counted: m.current_stock, reason: '' }">Adjust</button>
          <button class="btn btn-ghost btn-sm" @click="openEdit(m)">Edit</button>
          <button class="btn btn-ghost btn-sm" @click="removing = m">Delete</button>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit material' : 'New material'" @close="form = null">
      <form class="stack" id="matform" @submit.prevent="save">
        <label class="field"><span class="label">Name</span><input class="input" v-model="form.name" maxlength="80" required autofocus placeholder="e.g. Paneer" /></label>
        <div class="form-grid">
          <label class="field"><span class="label">Unit</span>
            <select class="input" v-model="form.unit"><option v-for="u in UNITS" :key="u" :value="u">{{ u }}</option></select>
          </label>
          <label class="field"><span class="label">Show stock in</span>
            <select class="input" v-model="form.display_unit"><option value="">{{ form.unit }} (same)</option><option v-for="u in displayChoices(form.unit)" :key="u" :value="u">{{ u }}</option></select>
          </label>
          <label class="field"><span class="label">Alert when stock is at or below ({{ form.unit }})</span>
            <input class="input" type="number" min="0" step="0.001" inputmode="decimal" v-model="form.min_stock" placeholder="0" /></label>
          <label class="field"><span class="label">Cost per {{ form.unit }} (Rs)</span>
            <input class="input" type="number" min="0" step="0.01" inputmode="decimal" v-model="form.cost" placeholder="0" /></label>
          <label v-if="!form.id" class="field"><span class="label">Opening stock ({{ form.unit }})</span>
            <input class="input" type="number" min="0" step="0.001" inputmode="decimal" v-model="form.opening_stock" placeholder="0" /></label>
        </div>
        <p class="hint">Stock is always kept in the unit you choose. Cost is updated automatically (weighted average) when you record a purchase.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="matform" :disabled="busy">Save</button></template>
    </Modal>

    <Modal v-if="waste" :title="`Wastage: ${waste.m.name}`" @close="waste = null">
      <form class="stack" id="wasteform" @submit.prevent="saveWaste">
        <p class="muted small">In stock: {{ num(waste.m.current_stock) }} {{ waste.m.unit }}</p>
        <label class="field"><span class="label">Quantity wasted ({{ waste.m.unit }})</span>
          <input class="input" type="number" min="0.001" step="0.001" inputmode="decimal" v-model="waste.quantity" required autofocus /></label>
        <label class="field"><span class="label">Reason</span>
          <input class="input" v-model="waste.reason" maxlength="200" required placeholder="e.g. Spoiled, spilled, expired" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="waste = null">Cancel</button><button class="btn" form="wasteform" :disabled="busy">Record wastage</button></template>
    </Modal>

    <Modal v-if="adjust" :title="`Adjust: ${adjust.m.name}`" @close="adjust = null">
      <form class="stack" id="adjform" @submit.prevent="saveAdjust">
        <p class="muted small">System stock: {{ num(adjust.m.current_stock) }} {{ adjust.m.unit }}. Enter what you actually counted; the difference is recorded.</p>
        <label class="field"><span class="label">Counted stock ({{ adjust.m.unit }})</span>
          <input class="input" type="number" min="0" step="0.001" inputmode="decimal" v-model="adjust.counted" required autofocus /></label>
        <label class="field"><span class="label">Reason (optional)</span>
          <input class="input" v-model="adjust.reason" maxlength="200" placeholder="Stock count correction" /></label>
        <p class="hint">Difference: {{ num((Number(adjust.counted) || 0) - adjust.m.current_stock) }} {{ adjust.m.unit }}</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="adjust = null">Cancel</button><button class="btn" form="adjform" :disabled="busy">Save count</button></template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete material"
      :message="`Delete &quot;${removing.name}&quot;? It is also removed from all recipes. Past history is kept.`"
      confirm-text="Delete" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
.stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 10px; }
.big { font-size: 22px; font-weight: 800; }
.search { max-width: 320px; flex: 1; min-width: 160px; }
.qty { white-space: nowrap; }
.title .badge { margin-left: 6px; vertical-align: middle; }
.wrapact { flex-wrap: wrap; justify-content: flex-end; }
@media (max-width: 700px) {
  .mrow { flex-wrap: wrap; }
  .mrow .grow { flex-basis: 60%; }
  .mrow .actions { width: 100%; justify-content: flex-start; }
}
</style>
