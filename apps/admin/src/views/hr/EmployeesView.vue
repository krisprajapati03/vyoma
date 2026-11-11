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
const rows = ref([])
const users = ref([])
const q = ref('')
const active = ref('1')
const form = ref(null)
const removing = ref(null)
let timer

async function load() {
  loading.value = true; error.value = ''
  try { rows.value = await api(`/employees?q=${encodeURIComponent(q.value)}&active=${active.value}`) }
  catch (e) { error.value = e.message } finally { loading.value = false }
}
function onSearch() { clearTimeout(timer); timer = setTimeout(load, 250) }
onMounted(async () => {
  load()
  try { users.value = await api('/employees/login-users') } catch { /* optional */ }
})

const blank = () => ({ id: '', name: '', phone: '', designation: '', joining_date: '', salary_type: 'monthly', salary: '', user_id: '', is_active: true, notes: '' })
const openEdit = (e) => { form.value = { ...e, salary: toRupees(e.base_salary), user_id: e.user_id || '' } }

async function save() {
  const f = form.value
  const base = f.salary === '' ? 0 : toPaise(f.salary)
  if (!(base >= 0)) return toast.error('Enter a valid salary')
  busy.value = true
  try {
    const body = { name: f.name, phone: f.phone, designation: f.designation, joining_date: f.joining_date, salary_type: f.salary_type,
      base_salary: base, user_id: f.user_id || null, is_active: f.is_active, notes: f.notes }
    await api(f.id ? `/employees/${f.id}` : '/employees', { method: f.id ? 'PUT' : 'POST', body })
    toast.ok('Employee saved'); form.value = null; await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function confirmRemove() {
  busy.value = true
  try { await api(`/employees/${removing.value.id}`, { method: 'DELETE' }); toast.ok('Employee deleted'); await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false; removing.value = null }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Employees</h1>
      <button class="btn" @click="form = blank()">+ Add employee</button>
    </div>

    <div class="card pad form-grid">
      <label class="field"><span class="label">Search</span><input class="input" type="search" v-model="q" placeholder="Name, phone or designation" @input="onSearch" /></label>
      <label class="field"><span class="label">Show</span>
        <select class="input" v-model="active" @change="load"><option value="1">Active</option><option value="0">Inactive</option><option value="">All</option></select>
      </label>
    </div>

    <p v-if="error" class="card pad error-text">{{ error }} <button class="btn btn-outline btn-sm" @click="load">Retry</button></p>
    <p v-else-if="loading" class="empty">Loading...</p>
    <div v-else-if="!rows.length" class="card empty">No employees found. Add your cooks, helpers and delivery staff here, then mark their attendance every day.</div>
    <div v-else class="card list">
      <div v-for="e in rows" :key="e.id" class="list-row" :class="{ off: !e.is_active }">
        <div class="grow">
          <div class="title">{{ e.name }} <span v-if="!e.is_active" class="badge off">Inactive</span></div>
          <div class="muted small">
            {{ e.designation || 'No designation' }}<span v-if="e.phone"> · {{ e.phone }}</span><span v-if="e.joining_date"> · Joined {{ dateLabel(e.joining_date) }}</span>
          </div>
          <div v-if="e.user_name" class="muted small">Login: {{ e.user_name }}</div>
        </div>
        <div class="right">
          <div class="bold">{{ formatINR(e.base_salary) }}</div>
          <div class="muted small">{{ e.salary_type === 'monthly' ? 'per month' : 'per day' }}</div>
        </div>
        <div class="actions">
          <button class="btn btn-outline btn-sm" @click="openEdit(e)">Edit</button>
          <button class="btn btn-ghost btn-sm" @click="removing = e">Delete</button>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit employee' : 'New employee'" @close="form = null">
      <form class="stack" id="empform" @submit.prevent="save">
        <div class="form-grid">
          <label class="field full"><span class="label">Name</span><input class="input" v-model="form.name" maxlength="100" required autofocus /></label>
          <label class="field"><span class="label">Phone</span><input class="input" type="tel" v-model="form.phone" maxlength="15" placeholder="Optional" /></label>
          <label class="field"><span class="label">Designation</span><input class="input" v-model="form.designation" maxlength="60" placeholder="e.g. Cook" /></label>
          <label class="field"><span class="label">Joining date</span><input class="input" type="date" v-model="form.joining_date" :max="todayStr()" /></label>
          <label class="field"><span class="label">Salary type</span>
            <select class="input" v-model="form.salary_type"><option value="monthly">Monthly salary</option><option value="daily">Daily wage</option></select>
          </label>
          <label class="field"><span class="label">{{ form.salary_type === 'monthly' ? 'Monthly salary (₹)' : 'Daily wage (₹)' }}</span>
            <input class="input" type="number" inputmode="decimal" step="0.01" min="0" v-model="form.salary" required />
          </label>
          <label class="field"><span class="label">Linked login (optional)</span>
            <select class="input" v-model="form.user_id"><option value="">No login</option><option v-for="u in users" :key="u.id" :value="u.id">{{ u.name }}</option></select>
          </label>
          <label class="field full"><span class="label">Notes</span><textarea class="input" v-model="form.notes" maxlength="1000" placeholder="Optional" /></label>
        </div>
        <label class="check"><input type="checkbox" v-model="form.is_active" /> Active (appears in attendance and payroll)</label>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="empform" :disabled="busy">Save</button></template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete employee"
      :message="`Delete ${removing.name}? An employee with attendance or salary records cannot be deleted. Mark them inactive instead.`"
      confirm-text="Delete" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.off { opacity: 0.7; }
.right { text-align: right; flex-shrink: 0; }
@media (max-width: 560px) { .list-row { flex-wrap: wrap; } .list-row .actions { width: 100%; } }
</style>
