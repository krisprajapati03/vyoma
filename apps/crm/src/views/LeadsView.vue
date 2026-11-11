<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { STAGES, label, fmtDate, fmtDateTime } from '@/lib/format'

const auth = useAuth()
const toast = useToast()
const router = useRouter()
const canWrite = computed(() => auth.can('leads.write'))
const canOnboard = computed(() => auth.can('onboarding.create'))

const leads = ref([])
const staff = ref([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const stage = ref('')
const owner = ref('')

let timer
watch([q, stage, owner], () => { clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams()
    if (q.value.trim()) p.set('q', q.value.trim())
    if (stage.value) p.set('stage', stage.value)
    if (owner.value) p.set('owner_id', owner.value)
    leads.value = await api('/crm/leads?' + p)
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(async () => {
  load()
  try { staff.value = await api('/crm/staff-options') } catch { /* optional */ }
})

// ----- add / edit
const form = ref(null)
const busy = ref(false)
const blank = () => ({ business_name: '', contact_name: '', phone: '', email: '', city: '', stage: 'new', notes: '', owner_id: auth.me?.id || '' })
const openNew = () => { form.value = blank() }
const openEdit = (l) => {
  form.value = { id: l.id, business_name: l.business_name, contact_name: l.contact_name, phone: l.phone, email: l.email, city: l.city, stage: l.stage, notes: l.notes, owner_id: l.owner_id || '' }
}
async function save() {
  const f = form.value
  busy.value = true
  try {
    const body = { business_name: f.business_name, contact_name: f.contact_name, phone: f.phone, email: f.email, city: f.city, stage: f.stage, notes: f.notes, owner_id: f.owner_id || null }
    await api(f.id ? `/crm/leads/${f.id}` : '/crm/leads', { method: f.id ? 'PUT' : 'POST', body })
    toast.ok('Lead saved')
    form.value = null
    await load()
    if (detail.value) openDetail(detail.value.lead.id)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// ----- detail (notes + stage)
const detail = ref(null)
const note = ref('')
async function openDetail(id) {
  try { detail.value = await api(`/crm/leads/${id}`) } catch (e) { toast.error(e.message) }
}
async function setStage(s) {
  try {
    await api(`/crm/leads/${detail.value.lead.id}/stage`, { method: 'POST', body: { stage: s } })
    await openDetail(detail.value.lead.id)
    load()
  } catch (e) { toast.error(e.message) }
}
async function addNote() {
  if (!note.value.trim()) return
  busy.value = true
  try {
    await api(`/crm/leads/${detail.value.lead.id}/notes`, { method: 'POST', body: { body: note.value } })
    note.value = ''
    await openDetail(detail.value.lead.id)
    load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const convert = (l) => router.push({ path: '/onboarding', query: { lead: l.id } })

// ----- delete
const del = ref(null)
async function remove() {
  busy.value = true
  try {
    await api(`/crm/leads/${del.value.id}`, { method: 'DELETE' })
    toast.ok('Lead deleted')
    del.value = null
    detail.value = null
    await load()
  } catch (e) { toast.error(e.message); del.value = null } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Leads</h1>
      <button v-if="canWrite" class="btn" @click="openNew">+ New lead</button>
    </div>

    <div class="card pad stack">
      <div class="filters">
        <input v-model="q" class="input" type="search" placeholder="Search name, phone, email, city" />
        <select v-model="owner" class="input" aria-label="Owner">
          <option value="">All owners</option>
          <option value="me">My leads</option>
          <option value="none">Unassigned</option>
          <option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </div>
      <div class="row wrap">
        <button class="btn btn-sm" :class="stage === '' ? '' : 'btn-outline'" @click="stage = ''">All</button>
        <button v-for="s in STAGES" :key="s" class="btn btn-sm" :class="stage === s ? '' : 'btn-outline'" @click="stage = s">{{ label(s) }}</button>
      </div>
    </div>

    <div class="card">
      <p v-if="loading && !leads.length" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!leads.length" class="empty">No leads match. {{ canWrite ? 'Add your first lead.' : '' }}</p>
      <div v-else class="list">
        <div v-for="l in leads" :key="l.id" class="list-row click" @click="openDetail(l.id)">
          <div class="grow">
            <div class="title">{{ l.business_name }}</div>
            <div class="small muted">{{ l.contact_name }} · {{ l.phone }}<span v-if="l.city"> · {{ l.city }}</span></div>
            <div class="small faint">Owner: {{ l.owner_name || 'unassigned' }} · {{ fmtDate(l.created_at) }}</div>
          </div>
          <span class="badge" :class="{ solid: l.stage === 'paid', off: l.stage === 'lost' }">{{ label(l.stage) }}</span>
          <div class="actions" @click.stop>
            <router-link v-if="l.brand_id" :to="'/brands/' + l.brand_id" class="btn btn-outline btn-sm">Restaurant</router-link>
            <button v-else-if="canOnboard && l.stage !== 'lost'" class="btn btn-sm" @click="convert(l)">Convert</button>
          </div>
        </div>
      </div>
    </div>

    <!-- lead detail -->
    <Modal v-if="detail" :title="detail.lead.business_name" wide @close="detail = null">
      <div class="stack">
        <div class="kv">
          <span class="muted">Contact</span><span>{{ detail.lead.contact_name }}</span>
          <span class="muted">Phone</span><span>{{ detail.lead.phone }}</span>
          <span class="muted">Email</span><span>{{ detail.lead.email || '-' }}</span>
          <span class="muted">City</span><span>{{ detail.lead.city || '-' }}</span>
          <span class="muted">Owner</span><span>{{ detail.lead.owner_name || 'Unassigned' }}</span>
          <span class="muted">Created</span><span>{{ fmtDateTime(detail.lead.created_at) }}</span>
        </div>
        <p v-if="detail.lead.notes" class="summary">{{ detail.lead.notes }}</p>

        <div v-if="canWrite" class="field"><span class="label">Stage</span>
          <div class="row wrap">
            <button v-for="s in STAGES" :key="s" class="btn btn-sm" :class="detail.lead.stage === s ? '' : 'btn-outline'" @click="setStage(s)">{{ label(s) }}</button>
          </div>
        </div>
        <div v-else class="row"><span class="muted">Stage</span><span class="badge">{{ label(detail.lead.stage) }}</span></div>

        <div v-if="canWrite" class="field"><span class="label">Add a note</span>
          <textarea v-model="note" class="input" maxlength="2000" placeholder="Call summary, next step..." />
          <div><button class="btn btn-outline btn-sm" :disabled="busy || !note.trim()" @click="addNote">Add note</button></div>
        </div>

        <div class="stack">
          <h3>History</h3>
          <p v-if="!detail.notes.length" class="muted">No notes yet.</p>
          <div v-for="n in detail.notes" :key="n.id" class="note">
            <div class="small muted">{{ n.author }} · {{ fmtDateTime(n.created_at) }}</div>
            <div>{{ n.body }}</div>
          </div>
        </div>
      </div>
      <template #footer>
        <button v-if="canWrite && !detail.lead.brand_id" class="btn btn-outline" @click="del = detail.lead">Delete</button>
        <button v-if="canWrite" class="btn btn-outline" @click="openEdit(detail.lead)">Edit</button>
        <router-link v-if="detail.lead.brand_id" :to="'/brands/' + detail.lead.brand_id" class="btn">Open restaurant</router-link>
        <button v-else-if="canOnboard && detail.lead.stage !== 'lost'" class="btn" @click="convert(detail.lead)">Convert to restaurant</button>
      </template>
    </Modal>

    <!-- add / edit -->
    <Modal v-if="form" :title="form.id ? 'Edit lead' : 'New lead'" wide @close="form = null">
      <form id="leadform" class="form-grid" @submit.prevent="save">
        <label class="field full"><span class="label">Restaurant / business name</span><input v-model="form.business_name" class="input" maxlength="120" required autofocus /></label>
        <label class="field"><span class="label">Contact person</span><input v-model="form.contact_name" class="input" maxlength="80" required /></label>
        <label class="field"><span class="label">Phone</span><input v-model="form.phone" class="input" type="tel" inputmode="tel" required /></label>
        <label class="field"><span class="label">Email</span><input v-model="form.email" class="input" type="email" /></label>
        <label class="field"><span class="label">City</span><input v-model="form.city" class="input" maxlength="60" /></label>
        <label class="field"><span class="label">Stage</span>
          <select v-model="form.stage" class="input"><option v-for="s in STAGES" :key="s" :value="s">{{ label(s) }}</option></select>
        </label>
        <label class="field"><span class="label">Assigned to</span>
          <select v-model="form.owner_id" class="input"><option value="">Unassigned</option><option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option></select>
        </label>
        <label class="field full"><span class="label">Notes</span><textarea v-model="form.notes" class="input" maxlength="2000" /></label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button class="btn" form="leadform" :disabled="busy">Save</button>
      </template>
    </Modal>

    <ConfirmModal v-if="del" title="Delete lead?" :message="`Delete ${del.business_name} and its notes? This cannot be undone.`" confirm-text="Delete" :busy="busy" @confirm="remove" @close="del = null" />
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1fr 200px; gap: 10px; }
.click { cursor: pointer; }
.kv { display: grid; grid-template-columns: 90px 1fr; gap: 6px 12px; }
.summary { white-space: pre-wrap; padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; background: var(--c-surface-alt); }
.note { padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; white-space: pre-wrap; }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
