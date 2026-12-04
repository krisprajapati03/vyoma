<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { STAGES, SOURCES, ACTIVITY_KINDS, OUTCOMES, label, fmtDate, fmtDateTime } from '@/lib/format'

const auth = useAuth()
const toast = useToast()
const router = useRouter()
const canWrite = computed(() => auth.can('leads.write'))
const canOnboard = computed(() => auth.can('onboarding.create'))

const leads = ref([])
const staff = ref([])
const reminders = ref([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const stage = ref('')
const owner = ref('')
const source = ref('')

let timer
watch([q, stage, owner, source], () => { clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams()
    if (q.value.trim()) p.set('q', q.value.trim())
    if (stage.value) p.set('stage', stage.value)
    if (owner.value) p.set('owner_id', owner.value)
    if (source.value) p.set('source', source.value)
    leads.value = await api('/crm/leads?' + p)
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
async function loadReminders() {
  try { reminders.value = await api('/crm/reminders') } catch { reminders.value = [] }
}
onMounted(async () => {
  load()
  loadReminders()
  try { staff.value = await api('/crm/staff-options') } catch { /* optional */ }
})

// ----- add / edit
const form = ref(null)
const busy = ref(false)
const blank = () => ({ business_name: '', contact_name: '', phone: '', email: '', city: '', stage: 'new', notes: '', owner_id: auth.me?.id || '', source: 'manual' })
const openNew = () => { form.value = blank() }
const openEdit = (l) => {
  form.value = { id: l.id, business_name: l.business_name, contact_name: l.contact_name, phone: l.phone, email: l.email, city: l.city, stage: l.stage, notes: l.notes, owner_id: l.owner_id || '', source: l.source, lost_reason: l.lost_reason }
}
async function save() {
  const f = form.value
  busy.value = true
  try {
    const body = { business_name: f.business_name, contact_name: f.contact_name, phone: f.phone, email: f.email, city: f.city, stage: f.stage, notes: f.notes, owner_id: f.owner_id || null, source: f.source, lost_reason: f.lost_reason || '' }
    const saved = await api(f.id ? `/crm/leads/${f.id}` : '/crm/leads', { method: f.id ? 'PUT' : 'POST', body })
    toast.ok(saved.duplicate ? `This phone already belongs to "${saved.business_name}". That lead was updated, no new lead was made.` : 'Lead saved')
    form.value = null
    await load()
    if (detail.value) openDetail(detail.value.lead.id)
    else if (saved.duplicate) openDetail(saved.id)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// ----- detail: one timeline of calls, notes, stage and owner changes
const detail = ref(null)
const owners = ref([])
const note = ref('')
async function openDetail(id) {
  try {
    const [d, h] = await Promise.all([api(`/crm/leads/${id}`), api(`/crm/leads/${id}/owner-history`).catch(() => [])])
    detail.value = d
    owners.value = h
  } catch (e) { toast.error(e.message) }
}
const KIND = Object.fromEntries(ACTIVITY_KINDS)
const OUT = Object.fromEntries(OUTCOMES)
const mins = (s) => (s ? `${Math.floor(s / 60)}m ${s % 60}s` : '')
const timeline = computed(() => {
  if (!detail.value) return []
  const items = []
  for (const n of detail.value.notes) items.push({ key: 'n' + n.id, at: n.created_at, who: n.author, title: n.author === 'System' ? 'System' : 'Note', body: n.body })
  for (const a of detail.value.activities || []) {
    const bits = [OUT[a.outcome] && a.outcome ? OUT[a.outcome] : '', mins(a.duration_sec)].filter(Boolean).join(' · ')
    items.push({ key: 'a' + a.id, at: a.created_at, who: a.user, title: KIND[a.kind] + (bits ? ' - ' + bits : ''), body: a.notes, remind: a.remind_at && !a.remind_done ? a.remind_at : null })
  }
  return items.sort((x, y) => new Date(y.at) - new Date(x.at))
})

async function setStage(s) {
  if (s === detail.value.lead.stage) return
  if (s === 'lost') { lost.value = { reason: '' }; return }
  await sendStage(s, '')
}
async function sendStage(s, reason) {
  try {
    await api(`/crm/leads/${detail.value.lead.id}/stage`, { method: 'POST', body: { stage: s, reason } })
    await openDetail(detail.value.lead.id)
    load()
  } catch (e) { toast.error(e.message) }
}
const lost = ref(null)
async function confirmLost() {
  busy.value = true
  await sendStage('lost', lost.value.reason)
  lost.value = null
  busy.value = false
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

// log a call / follow-up / demo, with an optional reminder
const act = ref({ kind: 'call', outcome: 'connected', minutes: '', notes: '', remind: '' })
const resetAct = () => { act.value = { kind: 'call', outcome: 'connected', minutes: '', notes: '', remind: '' } }
async function logActivity() {
  const a = act.value
  busy.value = true
  try {
    await api(`/crm/leads/${detail.value.lead.id}/activities`, {
      method: 'POST',
      body: {
        kind: a.kind, outcome: a.outcome, notes: a.notes,
        duration_sec: a.minutes ? Math.round(Number(a.minutes) * 60) : 0,
        remind_at: a.remind ? new Date(a.remind).toISOString() : null,
      },
    })
    toast.ok('Saved')
    resetAct()
    await openDetail(detail.value.lead.id)
    load()
    loadReminders()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function claim() {
  busy.value = true
  try {
    await api(`/crm/leads/${detail.value.lead.id}/claim`, { method: 'POST' })
    toast.ok('This lead is yours now')
    await openDetail(detail.value.lead.id)
    load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function doneReminder(r) {
  try {
    await api(`/crm/reminders/${r.id}/done`, { method: 'POST' })
    loadReminders()
    load()
  } catch (e) { toast.error(e.message) }
}

const convert = (l) => router.push({ path: '/onboarding', query: { lead: l.id } })
const closed = (s) => s === 'lost'

// ----- delete (hides the lead; its history is kept)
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

    <div v-if="reminders.length" class="card pad stack">
      <h3>Follow-ups for today ({{ reminders.length }})</h3>
      <div class="list">
        <div v-for="r in reminders" :key="r.id" class="list-row">
          <div class="grow click" @click="openDetail(r.lead_id)">
            <div class="title">{{ r.business_name }} <span v-if="r.overdue" class="badge off">Overdue</span></div>
            <div class="small muted">{{ r.contact_name }} · {{ r.phone }} · {{ fmtDateTime(r.remind_at) }}</div>
            <div v-if="r.notes" class="small faint">{{ r.notes }}</div>
          </div>
          <button v-if="canWrite" class="btn btn-outline btn-sm" @click="doneReminder(r)">Done</button>
        </div>
      </div>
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
        <select v-model="source" class="input" aria-label="Source">
          <option value="">All sources</option>
          <option v-for="s in SOURCES" :key="s" :value="s">{{ label(s) }}</option>
        </select>
      </div>
      <div class="row wrap">
        <button class="btn btn-sm" :class="stage === '' ? '' : 'btn-outline'" @click="stage = ''">All</button>
        <button v-for="s in STAGES" :key="s" class="btn btn-sm" :class="stage === s ? '' : 'btn-outline'" @click="stage = s">{{ label(s) }}</button>
      </div>
    </div>

    <div class="card">
      <p v-if="loading && !leads.length" class="empty">Loading</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!leads.length" class="empty">No leads match. {{ canWrite ? 'Add your first lead.' : '' }}</p>
      <div v-else class="list">
        <div v-for="l in leads" :key="l.id" class="list-row click" @click="openDetail(l.id)">
          <div class="grow">
            <div class="title">{{ l.business_name }} <span v-if="l.is_hot" class="badge solid">Hot</span></div>
            <div class="small muted">{{ l.contact_name }} · {{ l.phone }}<span v-if="l.city"> · {{ l.city }}</span></div>
            <div class="small faint">
              Owner: {{ l.owner_name || 'unassigned' }} · {{ label(l.source) }} · {{ l.calls }} call{{ l.calls === 1 ? '' : 's' }} · {{ fmtDate(l.created_at) }}
              <span v-if="l.next_followup"> · Follow-up {{ fmtDateTime(l.next_followup) }}</span>
            </div>
          </div>
          <span class="badge" :class="{ solid: l.stage === 'paid', off: closed(l.stage) }">{{ label(l.stage) }}</span>
          <div class="actions" @click.stop>
            <router-link v-if="l.brand_id" :to="'/brands/' + l.brand_id" class="btn btn-outline btn-sm">Restaurant</router-link>
            <button v-else-if="canOnboard && !closed(l.stage)" class="btn btn-sm" @click="convert(l)">Convert</button>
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
          <span class="muted">Source</span>
          <span>{{ label(detail.lead.source) }}<span v-if="detail.lead.utm_campaign"> · {{ detail.lead.utm_campaign }}</span>
            <span v-if="detail.lead.reenquiry_count"> · {{ detail.lead.reenquiry_count }} re-enquir{{ detail.lead.reenquiry_count === 1 ? 'y' : 'ies' }}</span></span>
          <span class="muted">Owner</span>
          <span>{{ detail.lead.owner_name || 'Unassigned' }}
            <button v-if="canWrite && !detail.lead.owner_id" class="btn btn-sm" :disabled="busy" @click="claim">Claim this lead</button></span>
          <span class="muted">Created</span><span>{{ fmtDateTime(detail.lead.created_at) }}</span>
          <template v-if="detail.lead.stage === 'lost' && detail.lead.lost_reason"><span class="muted">Lost because</span><span>{{ detail.lead.lost_reason }}</span></template>
        </div>
        <p v-if="detail.lead.notes" class="summary">{{ detail.lead.notes }}</p>

        <div v-if="canWrite" class="field"><span class="label">Stage</span>
          <div class="row wrap">
            <button v-for="s in STAGES" :key="s" class="btn btn-sm" :class="detail.lead.stage === s ? '' : 'btn-outline'" @click="setStage(s)">{{ label(s) }}</button>
          </div>
          <span class="small faint">Trial, Trial expired, Paid and Not renewed follow the restaurant's subscription by themselves.</span>
        </div>
        <div v-else class="row"><span class="muted">Stage</span><span class="badge">{{ label(detail.lead.stage) }}</span></div>

        <form v-if="canWrite" class="card pad stack" @submit.prevent="logActivity">
          <h3>Log a call or follow-up</h3>
          <div class="form-grid">
            <label class="field"><span class="label">What</span>
              <select v-model="act.kind" class="input"><option v-for="k in ACTIVITY_KINDS" :key="k[0]" :value="k[0]">{{ k[1] }}</option></select>
            </label>
            <label class="field"><span class="label">Outcome</span>
              <select v-model="act.outcome" class="input"><option v-for="o in OUTCOMES" :key="o[0]" :value="o[0]">{{ o[1] }}</option></select>
            </label>
            <label class="field"><span class="label">Talk time (minutes)</span><input v-model="act.minutes" class="input" type="number" min="0" max="360" step="0.5" inputmode="decimal" /></label>
            <label class="field"><span class="label">Remind me on</span><input v-model="act.remind" class="input" type="datetime-local" /></label>
            <label class="field full"><span class="label">Notes</span><textarea v-model="act.notes" class="input" maxlength="2000" placeholder="What was said, what is next" /></label>
          </div>
          <div><button class="btn btn-sm" :disabled="busy">Save</button></div>
        </form>

        <div v-if="canWrite" class="field"><span class="label">Add a note</span>
          <textarea v-model="note" class="input" maxlength="2000" placeholder="Anything worth remembering" />
          <div><button class="btn btn-outline btn-sm" :disabled="busy || !note.trim()" @click="addNote">Add note</button></div>
        </div>

        <div class="stack">
          <h3>History</h3>
          <p v-if="!timeline.length" class="muted">Nothing yet.</p>
          <div v-for="t in timeline" :key="t.key" class="note">
            <div class="small muted">{{ t.who }} · {{ fmtDateTime(t.at) }} · <strong>{{ t.title }}</strong></div>
            <div v-if="t.body">{{ t.body }}</div>
            <div v-if="t.remind" class="small faint">Reminder: {{ fmtDateTime(t.remind) }}</div>
          </div>
        </div>
        <div v-if="owners.length" class="stack">
          <h3>Owners</h3>
          <div v-for="(o, i) in owners" :key="i" class="small muted">{{ fmtDateTime(o.created_at) }} · {{ o.from || 'nobody' }} to {{ o.to || 'nobody' }} (by {{ o.by }})</div>
        </div>
      </div>
      <template #footer>
        <button v-if="canWrite && !detail.lead.brand_id" class="btn btn-outline" @click="del = detail.lead">Delete</button>
        <button v-if="canWrite" class="btn btn-outline" @click="openEdit(detail.lead)">Edit</button>
        <router-link v-if="detail.lead.brand_id" :to="'/brands/' + detail.lead.brand_id" class="btn">Open restaurant</router-link>
        <button v-else-if="canOnboard && !closed(detail.lead.stage)" class="btn" @click="convert(detail.lead)">Convert to restaurant</button>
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
        <label class="field"><span class="label">Source</span>
          <select v-model="form.source" class="input"><option v-for="s in SOURCES" :key="s" :value="s">{{ label(s) }}</option></select>
        </label>
        <label class="field"><span class="label">Stage</span>
          <select v-model="form.stage" class="input"><option v-for="s in STAGES" :key="s" :value="s">{{ label(s) }}</option></select>
        </label>
        <label class="field"><span class="label">Assigned to</span>
          <select v-model="form.owner_id" class="input"><option value="">Unassigned</option><option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option></select>
        </label>
        <label v-if="form.stage === 'lost'" class="field"><span class="label">Why was it lost?</span><input v-model="form.lost_reason" class="input" maxlength="300" /></label>
        <label class="field full"><span class="label">Notes</span><textarea v-model="form.notes" class="input" maxlength="2000" /></label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button class="btn" form="leadform" :disabled="busy">Save</button>
      </template>
    </Modal>

    <Modal v-if="lost" title="Mark lead as lost" @close="lost = null">
      <label class="field"><span class="label">Why was it lost? (price, not interested, closed, no answer...)</span>
        <input v-model="lost.reason" class="input" maxlength="300" autofocus @keyup.enter="confirmLost" />
      </label>
      <template #footer>
        <button class="btn btn-outline" @click="lost = null">Cancel</button>
        <button class="btn" :disabled="busy" @click="confirmLost">Mark as lost</button>
      </template>
    </Modal>

    <ConfirmModal v-if="del" title="Delete lead?" :message="`Hide ${del.business_name} from the lists? Its calls and notes are kept in the history.`" confirm-text="Delete" :busy="busy" @confirm="remove" @close="del = null" />
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1fr 200px 160px; gap: 10px; }
.click { cursor: pointer; }
.kv { display: grid; grid-template-columns: 90px 1fr; gap: 6px 12px; }
.summary { white-space: pre-wrap; padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; background: var(--c-surface-alt); }
.note { padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; white-space: pre-wrap; }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
