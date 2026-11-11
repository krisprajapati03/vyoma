<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { todayStr, dateLabel } from './common.js'

const toast = useToast()
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const employees = ref([])
const advances = ref([])
const balances = ref({ employees: [], total_outstanding: 0 })
const empFilter = ref('')
const form = ref(null)
const removing = ref(null)

async function load() {
  loading.value = true; error.value = ''
  try {
    const [e, a, b] = await Promise.all([
      api('/employees?active=1'),
      api(`/advances${empFilter.value ? `?employee_id=${empFilter.value}` : ''}`),
      api('/advances/balances'),
    ])
    employees.value = e; advances.value = a; balances.value = b
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const openAdd = () => { form.value = { id: '', employee_id: empFilter.value || employees.value[0]?.id || '', advance_date: todayStr(), amount: '', note: '' } }
const openEdit = (a) => { form.value = { id: a.id, employee_id: a.employee_id, advance_date: a.advance_date, amount: toRupees(a.amount), note: a.note } }

async function save() {
  const f = form.value
  const amount = toPaise(f.amount)
  if (!f.employee_id) return toast.error('Choose an employee')
  if (!(amount > 0)) return toast.error('Enter an amount')
  busy.value = true
  try {
    await api(f.id ? `/advances/${f.id}` : '/advances', { method: f.id ? 'PUT' : 'POST', body: { employee_id: f.employee_id, advance_date: f.advance_date, amount, note: f.note } })
    toast.ok('Advance saved'); form.value = null; await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function confirmRemove() {
  busy.value = true
  try { await api(`/advances/${removing.value.id}`, { method: 'DELETE' }); toast.ok('Advance deleted'); await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false; removing.value = null }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Salary advances</h1>
      <button class="btn" :disabled="!employees.length" @click="openAdd">+ Give advance</button>
    </div>

    <p v-if="error" class="card pad error-text">{{ error }} <button class="btn btn-outline btn-sm" @click="load">Retry</button></p>
    <p v-else-if="loading" class="empty">Loading...</p>
    <template v-else>
      <div class="card pad">
        <div class="muted small">Total still to recover</div>
        <div class="big">{{ formatINR(balances.total_outstanding) }}</div>
      </div>

      <div v-if="balances.employees.length" class="stack">
        <h3>Balance per employee</h3>
        <div class="card list">
          <div v-for="b in balances.employees" :key="b.employee_id" class="list-row">
            <div class="grow"><div class="title">{{ b.name }}</div><div class="muted small">Given {{ formatINR(b.given) }} · Recovered {{ formatINR(b.recovered) }}</div></div>
            <div class="bold">{{ formatINR(b.outstanding) }}</div>
          </div>
        </div>
      </div>

      <div class="stack">
        <div class="row"><h3>All advances</h3><span class="spacer" />
          <select class="input pick" v-model="empFilter" @change="load" aria-label="Filter by employee"><option value="">All employees</option><option v-for="e in employees" :key="e.id" :value="e.id">{{ e.name }}</option></select>
        </div>
        <div v-if="!advances.length" class="card empty">No advances yet. Advances you give are recovered from the salary in Payroll.</div>
        <div v-else class="card list">
          <div v-for="a in advances" :key="a.id" class="list-row">
            <div class="grow">
              <div class="title">{{ a.employee_name }}</div>
              <div class="muted small">{{ dateLabel(a.advance_date) }}<span v-if="a.note"> · {{ a.note }}</span></div>
              <div class="small">Recovered {{ formatINR(a.recovered) }} · <b>{{ a.outstanding > 0 ? `${formatINR(a.outstanding)} pending` : 'Fully recovered' }}</b></div>
            </div>
            <div class="bold">{{ formatINR(a.amount) }}</div>
            <div class="actions">
              <button class="btn btn-outline btn-sm" @click="openEdit(a)">Edit</button>
              <button v-if="!a.recovered" class="btn btn-ghost btn-sm" @click="removing = a">Delete</button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <Modal v-if="form" :title="form.id ? 'Edit advance' : 'Give advance'" @close="form = null">
      <form class="stack" id="advform" @submit.prevent="save">
        <label class="field"><span class="label">Employee</span>
          <select class="input" v-model="form.employee_id" :disabled="!!form.id" required><option v-for="e in employees" :key="e.id" :value="e.id">{{ e.name }}</option></select>
        </label>
        <div class="form-grid">
          <label class="field"><span class="label">Amount (₹)</span><input class="input" type="number" inputmode="decimal" step="0.01" min="0.01" v-model="form.amount" required autofocus /></label>
          <label class="field"><span class="label">Date</span><input class="input" type="date" v-model="form.advance_date" :max="todayStr()" required /></label>
          <label class="field full"><span class="label">Note</span><input class="input" v-model="form.note" maxlength="300" placeholder="Optional, e.g. festival" /></label>
        </div>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="advform" :disabled="busy">Save</button></template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete advance"
      :message="`Delete the advance of ${formatINR(removing.amount)} given to ${removing.employee_name}?`"
      confirm-text="Delete" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.big { font-size: 28px; font-weight: 800; }
.pick { max-width: 220px; }
@media (max-width: 560px) { .list-row { flex-wrap: wrap; } .list-row .actions { width: 100%; } }
</style>
