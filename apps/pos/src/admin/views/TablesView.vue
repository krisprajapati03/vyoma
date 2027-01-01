<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import QrSheet from '@/admin/components/QrSheet.vue'
import { useAuth } from '@/stores/auth'

const toast = useToast()
const auth = useAuth()
const qrFor = ref(null) // list of tables to show as QR cards
const areas = ref([])
const tables = ref([])
const loading = ref(true)
const busy = ref(false)

const areaForm = ref(null)
const tableForm = ref(null)
const bulkForm = ref(null)
const removing = ref(null) // { kind: 'area'|'table', row }

async function load() {
  loading.value = true
  try { ;[areas.value, tables.value] = await Promise.all([api('/areas'), api('/tables')]) }
  catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

// tables grouped by area, "No area" last
const groups = computed(() => {
  const g = areas.value.map((a) => ({ id: a.id, name: a.name, tables: tables.value.filter((t) => t.area_id === a.id) }))
  const loose = tables.value.filter((t) => !t.area_id)
  if (loose.length) g.push({ id: null, name: 'No area', tables: loose })
  return g
})

async function run(fn, okText) {
  busy.value = true
  try { await fn(); if (okText) toast.ok(okText); await load(); return true }
  catch (e) { toast.error(e.message); return false } finally { busy.value = false }
}

const saveArea = async () => {
  const f = areaForm.value
  if (await run(() => api(f.id ? `/areas/${f.id}` : '/areas', { method: f.id ? 'PUT' : 'POST', body: { name: f.name, sort_order: Number(f.sort_order) || 0 } }), 'Area saved')) areaForm.value = null
}
const saveTable = async () => {
  const f = tableForm.value
  const body = { name: f.name, seats: Number(f.seats), area_id: f.area_id || null }
  if (await run(() => api(f.id ? `/tables/${f.id}` : '/tables', { method: f.id ? 'PUT' : 'POST', body }), 'Table saved')) tableForm.value = null
}
const saveBulk = async () => {
  const f = bulkForm.value
  const body = { prefix: f.prefix, count: Number(f.count), seats: Number(f.seats), area_id: f.area_id || null }
  if (await run(async () => { const r = await api('/tables/bulk', { method: 'POST', body }); toast.ok(`${r.created} tables created`) })) bulkForm.value = null
}
const regenerate = async (t) => {
  await run(async () => { await api(`/tables/${t.id}/regenerate-qr`, { method: 'POST' }) }, 'New QR created. Print it again; the old QR no longer works')
  qrFor.value = tables.value.filter((x) => x.id === t.id)
}
const confirmRemove = async () => {
  const { kind, row } = removing.value
  await run(() => api(`/${kind === 'area' ? 'areas' : 'tables'}/${row.id}`, { method: 'DELETE' }), 'Removed')
  removing.value = null
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Tables</h1>
      <button v-if="tables.length" class="btn btn-outline" @click="qrFor = tables">Print QR codes</button>
      <button class="btn btn-outline" @click="bulkForm = { prefix: 'T', count: 10, seats: 4, area_id: areas[0]?.id || '' }">Add many</button>
      <button class="btn" @click="tableForm = { name: '', seats: 4, area_id: areas[0]?.id || '' }">+ Add table</button>
    </div>

    <!-- areas -->
    <div class="card pad stack">
      <div class="row">
        <h3>Areas</h3><span class="spacer" />
        <button class="btn btn-outline btn-sm" @click="areaForm = { name: '', sort_order: areas.length + 1 }">+ Add area</button>
      </div>
      <p v-if="!areas.length" class="muted small">Areas group your tables, for example Ground Floor, Terrace, AC Hall. They are optional.</p>
      <div class="row wrap">
        <span v-for="a in areas" :key="a.id" class="area">
          <button class="link" @click="areaForm = { id: a.id, name: a.name, sort_order: a.sort_order }">{{ a.name }} · {{ a.table_count }}</button>
          <button class="x" aria-label="Delete area" @click="removing = { kind: 'area', row: a }">✕</button>
        </span>
      </div>
    </div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="!tables.length" class="card empty">No tables yet. Use "Add many" to create T1 to T10 in one go.</div>

    <section v-for="g in groups" :key="g.id || 'none'" class="stack">
      <h3>{{ g.name }} <span class="muted small">({{ g.tables.length }})</span></h3>
      <div class="grid">
        <div v-for="t in g.tables" :key="t.id" class="card tcard">
          <div class="tn">{{ t.name }}</div>
          <div class="small muted">{{ t.seats }} seats</div>
          <span class="badge" :class="{ solid: t.status !== 'free' }">{{ t.status.replace('_', ' ') }}</span>
          <div class="row" style="margin-top:8px">
            <button class="btn btn-outline btn-sm" @click="qrFor = [t]">QR</button>
            <button class="btn btn-outline btn-sm" @click="tableForm = { id: t.id, name: t.name, seats: t.seats, area_id: t.area_id || '' }">Edit</button>
            <button class="btn btn-ghost btn-sm" @click="removing = { kind: 'table', row: t }">Delete</button>
          </div>
        </div>
      </div>
    </section>

    <Modal v-if="areaForm" :title="areaForm.id ? 'Edit area' : 'New area'" @close="areaForm = null">
      <form class="stack" id="areaform" @submit.prevent="saveArea">
        <label class="field"><span class="label">Area name</span><input class="input" v-model="areaForm.name" maxlength="60" required autofocus placeholder="e.g. Ground Floor" /></label>
        <label class="field"><span class="label">Show order</span><input class="input" type="number" min="0" v-model="areaForm.sort_order" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="areaForm = null">Cancel</button><button class="btn" form="areaform" :disabled="busy">Save</button></template>
    </Modal>

    <Modal v-if="tableForm" :title="tableForm.id ? 'Edit table' : 'New table'" @close="tableForm = null">
      <form class="stack" id="tableform" @submit.prevent="saveTable">
        <label class="field"><span class="label">Table name</span><input class="input" v-model="tableForm.name" maxlength="30" required autofocus placeholder="e.g. T1" /></label>
        <label class="field"><span class="label">Seats</span><input class="input" type="number" min="1" max="50" v-model="tableForm.seats" required /></label>
        <label class="field"><span class="label">Area</span>
          <select class="input" v-model="tableForm.area_id"><option value="">No area</option><option v-for="a in areas" :key="a.id" :value="a.id">{{ a.name }}</option></select>
        </label>
      </form>
      <template #footer><button class="btn btn-outline" @click="tableForm = null">Cancel</button><button class="btn" form="tableform" :disabled="busy">Save</button></template>
    </Modal>

    <Modal v-if="bulkForm" title="Add many tables" @close="bulkForm = null">
      <form class="stack" id="bulkform" @submit.prevent="saveBulk">
        <div class="form-grid">
          <label class="field"><span class="label">Name starts with</span><input class="input" v-model="bulkForm.prefix" maxlength="20" placeholder="T" /></label>
          <label class="field"><span class="label">How many</span><input class="input" type="number" min="1" max="100" v-model="bulkForm.count" required /></label>
          <label class="field"><span class="label">Seats each</span><input class="input" type="number" min="1" max="50" v-model="bulkForm.seats" required /></label>
          <label class="field"><span class="label">Area</span>
            <select class="input" v-model="bulkForm.area_id"><option value="">No area</option><option v-for="a in areas" :key="a.id" :value="a.id">{{ a.name }}</option></select>
          </label>
        </div>
        <p class="hint">Creates {{ bulkForm.prefix.trim() }}1 to {{ bulkForm.prefix.trim() }}{{ bulkForm.count }}. Names that already exist are skipped.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="bulkForm = null">Cancel</button><button class="btn" form="bulkform" :disabled="busy">Create</button></template>
    </Modal>

    <QrSheet v-if="qrFor" :tables="qrFor" :outlet="auth.outlet?.name || ''" @close="qrFor = null" @regenerate="regenerate" />

    <ConfirmModal v-if="removing" :title="removing.kind === 'area' ? 'Delete area' : 'Delete table'"
      :message="`Delete &quot;${removing.row.name}&quot;? ${removing.kind === 'table' ? 'A table in use cannot be deleted.' : 'The area must have no tables.'}`"
      confirm-text="Delete" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 10px; }
.tcard { padding: 12px; display: flex; flex-direction: column; gap: 4px; align-items: flex-start; }
.tn { font-size: 18px; font-weight: 800; }
.area { display: inline-flex; border: 1px solid var(--c-border-strong); border-radius: 999px; overflow: hidden; }
.area .link, .area .x { border: 0; background: transparent; cursor: pointer; padding: 6px 12px; font-weight: 600; min-height: 34px; }
.area .link:hover, .area .x:hover { background: var(--c-hover); }
.area .x { border-left: 1px solid var(--c-border); padding: 6px 10px; color: var(--c-text-muted); }
</style>
