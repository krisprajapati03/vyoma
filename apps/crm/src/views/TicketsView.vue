<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import { label, fmtDate } from '@/lib/format'

const route = useRoute()
const router = useRouter()
const auth = useAuth()
const toast = useToast()

const tickets = ref([])
const staff = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const q = ref('')
const status = ref('active')
const priority = ref('')
const assigned = ref('')
const brand = ref(route.query.brand || '')

let timer
watch([q, status, priority, assigned], () => { clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams()
    if (q.value.trim()) p.set('q', q.value.trim())
    if (status.value) p.set('status', status.value)
    if (priority.value) p.set('priority', priority.value)
    if (assigned.value) p.set('assigned_to', assigned.value)
    if (brand.value) p.set('brand_id', brand.value)
    tickets.value = await api('/crm/tickets?' + p)
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(async () => {
  load()
  try { staff.value = await api('/crm/staff-options') } catch { /* optional */ }
})
const clearBrand = () => { brand.value = ''; router.replace('/tickets'); load() }

// ----- new ticket
const form = ref(null)
const brands = ref([])
const outlets = ref([])
const canPickBrand = computed(() => auth.can('brands.view'))
async function openNew() {
  if (canPickBrand.value && !brands.value.length) {
    try { brands.value = await api('/crm/brands') } catch { /* optional */ }
  }
  form.value = { brand_id: brand.value || '', outlet_id: '', subject: '', description: '', priority: 'medium', assigned_to: '' }
  if (form.value.brand_id) loadOutlets()
}
async function loadOutlets() {
  form.value.outlet_id = ''
  outlets.value = []
  if (!form.value.brand_id) return
  try { outlets.value = (await api(`/crm/brands/${form.value.brand_id}`)).outlets } catch { /* optional */ }
}
async function create() {
  const f = form.value
  busy.value = true
  try {
    const res = await api('/crm/tickets', { method: 'POST', body: { ...f, brand_id: f.brand_id || null, outlet_id: f.outlet_id || null, assigned_to: f.assigned_to || null } })
    toast.ok('Ticket created')
    router.push('/tickets/' + res.id)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Support tickets</h1>
      <button v-if="auth.can('tickets.write')" class="btn" @click="openNew">+ New ticket</button>
    </div>

    <div class="card pad stack">
      <div class="filters">
        <input v-model="q" class="input" type="search" placeholder="Search subject, restaurant or T-number" />
        <select v-model="status" class="input" aria-label="Status">
          <option value="active">Open and in progress</option><option value="">All</option><option value="open">Open</option>
          <option value="in_progress">In progress</option><option value="resolved">Resolved</option><option value="closed">Closed</option>
        </select>
        <select v-model="priority" class="input" aria-label="Priority">
          <option value="">Any priority</option><option value="urgent">Urgent</option><option value="high">High</option><option value="medium">Medium</option><option value="low">Low</option>
        </select>
        <select v-model="assigned" class="input" aria-label="Assigned to">
          <option value="">Anyone</option><option value="me">Assigned to me</option><option value="none">Unassigned</option>
          <option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </div>
      <p v-if="brand" class="small">Showing one restaurant only. <button class="btn btn-ghost btn-sm" @click="clearBrand">Show all</button></p>
    </div>

    <div class="card">
      <p v-if="loading && !tickets.length" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!tickets.length" class="empty">No tickets match.</p>
      <div v-else class="list">
        <router-link v-for="t in tickets" :key="t.id" :to="'/tickets/' + t.id" class="list-row rowlink">
          <div class="grow">
            <div class="title">T-{{ t.ticket_no }} · {{ t.subject }}</div>
            <div class="small muted">{{ t.brand || 'No restaurant' }}<span v-if="t.outlet"> · {{ t.outlet }}</span></div>
            <div class="small faint">{{ t.assigned_name ? 'Assigned to ' + t.assigned_name : 'Unassigned' }} · {{ fmtDate(t.created_at) }} · {{ t.comments }} comment(s)</div>
          </div>
          <div class="right">
            <span class="badge" :class="{ solid: t.priority === 'urgent' || t.priority === 'high' }">{{ label(t.priority) }}</span>
            <div><span class="badge" :class="{ off: t.status === 'resolved' || t.status === 'closed' }">{{ label(t.status) }}</span></div>
          </div>
        </router-link>
      </div>
    </div>

    <Modal v-if="form" title="New ticket" wide @close="form = null">
      <form id="tkform" class="form-grid" @submit.prevent="create">
        <label class="field full"><span class="label">Subject</span><input v-model="form.subject" class="input" maxlength="160" required autofocus /></label>
        <label v-if="canPickBrand" class="field"><span class="label">Restaurant</span>
          <select v-model="form.brand_id" class="input" @change="loadOutlets"><option value="">Not linked</option><option v-for="b in brands" :key="b.id" :value="b.id">{{ b.name }}</option></select>
        </label>
        <label v-if="canPickBrand" class="field"><span class="label">Outlet</span>
          <select v-model="form.outlet_id" class="input" :disabled="!form.brand_id"><option value="">Any outlet</option><option v-for="o in outlets" :key="o.id" :value="o.id">{{ o.name }}</option></select>
        </label>
        <label class="field"><span class="label">Priority</span>
          <select v-model="form.priority" class="input"><option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option><option value="urgent">Urgent</option></select>
        </label>
        <label class="field"><span class="label">Assign to</span>
          <select v-model="form.assigned_to" class="input"><option value="">Unassigned</option><option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option></select>
        </label>
        <label class="field full"><span class="label">Details</span><textarea v-model="form.description" class="input" maxlength="4000" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="tkform" :disabled="busy">Create ticket</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1.4fr 1fr 1fr 1fr; gap: 10px; }
.rowlink { text-decoration: none; }
@media (max-width: 860px) { .filters { grid-template-columns: 1fr 1fr; } }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
