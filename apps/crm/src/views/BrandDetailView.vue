<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import SubActions from '@/components/SubActions.vue'
import { label, fmtDate, fmtDateTime, daysText, STATES, copyText } from '@/lib/format'

const route = useRoute()
const toast = useToast()
const auth = useAuth()
const id = route.params.id

const d = ref(null)
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load() {
  try { d.value = await api(`/crm/brands/${id}`); error.value = '' } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const b = computed(() => d.value?.brand)
const cur = computed(() => (d.value?.subscriptions || []).find((s) => s.status !== 'cancelled') || d.value?.subscriptions?.[0] || null)
const stateName = (s) => STATES.find((x) => x[0] === s)?.[1] || s

// ----- brand edit
const edit = ref(null)
const openEdit = () => { edit.value = { name: b.value.name, legal_name: d.value.legal_name, owner_name: b.value.owner_name, phone: b.value.phone, email: b.value.email } }
async function saveBrand() {
  busy.value = true
  try { await api(`/crm/brands/${id}`, { method: 'PUT', body: edit.value }); toast.ok('Saved'); edit.value = null; await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// ----- suspend / activate brand
const brandConfirm = ref(null)
const reason = ref('')
async function setBrandActive() {
  busy.value = true
  try {
    await api(`/crm/brands/${id}/status`, { method: 'POST', body: { is_active: brandConfirm.value, reason: reason.value } })
    toast.ok(brandConfirm.value ? 'Restaurant activated' : 'Restaurant suspended')
    brandConfirm.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// ----- outlets
const outletForm = ref(null)
const openOutlet = (o) => {
  outletForm.value = o
    ? { id: o.id, name: o.name, code: o.code, city: o.city, state_code: o.state_code || '27', phone: o.phone, address: o.address }
    : { name: '', code: '', city: '', state_code: '27', phone: '', address: '' }
}
async function saveOutlet() {
  const f = outletForm.value
  busy.value = true
  try {
    const body = { name: f.name, code: f.code, city: f.city, state_code: f.state_code, phone: f.phone, address: f.address }
    if (f.id) { delete body.code; await api(`/crm/outlets/${f.id}`, { method: 'PUT', body }) } else await api(`/crm/brands/${id}/outlets`, { method: 'POST', body })
    toast.ok('Outlet saved')
    outletForm.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const outletStatus = ref(null) // { outlet, status }
async function setOutletStatus() {
  busy.value = true
  try {
    await api(`/crm/outlets/${outletStatus.value.outlet.id}/status`, { method: 'POST', body: { status: outletStatus.value.status, reason: reason.value } })
    toast.ok('Outlet is now ' + outletStatus.value.status)
    outletStatus.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const askOutlet = (outlet, status) => { reason.value = ''; outletStatus.value = { outlet, status } }
const askBrand = (active) => { reason.value = ''; brandConfirm.value = active }

// ----- restaurant users (password / PIN reset)
const users = ref(null)
const usersLoading = ref(false)
const secret = ref(null)
const resetAsk = ref(null)
async function openUsers() {
  users.value = []
  usersLoading.value = true
  try { users.value = await api(`/crm/brands/${id}/users`) } catch (e) { toast.error(e.message); users.value = null } finally { usersLoading.value = false }
}
async function doReset() {
  busy.value = true
  try {
    secret.value = await api(`/crm/restaurant-users/${resetAsk.value.user.id}/reset`, { method: 'POST', body: { kind: resetAsk.value.kind } })
    resetAsk.value = null
  } catch (e) { toast.error(e.message); resetAsk.value = null } finally { busy.value = false }
}
async function copy(t) { toast.show((await copyText(t)) ? 'Copied' : 'Could not copy, select it by hand') }
</script>

<template>
  <div class="page">
    <div class="page-head"><router-link to="/brands" class="btn btn-ghost btn-sm">← Restaurants</router-link></div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>

    <template v-else-if="d">
      <div class="card pad stack">
        <div class="row wrap">
          <h1>{{ b.name }}</h1>
          <span class="badge" :class="b.is_active ? 'solid' : 'off'">{{ b.is_active ? 'Active' : 'Suspended' }}</span>
          <span class="spacer" />
          <button v-if="auth.can('brands.write')" class="btn btn-outline btn-sm" @click="openEdit">Edit details</button>
          <button v-if="auth.can('brands.status') && b.is_active" class="btn btn-outline btn-sm" @click="askBrand(false)">Suspend</button>
          <button v-if="auth.can('brands.status') && !b.is_active" class="btn btn-sm" @click="askBrand(true)">Activate</button>
        </div>
        <div class="kv">
          <span class="muted">Legal name</span><span>{{ d.legal_name || '-' }}</span>
          <span class="muted">Owner</span><span>{{ b.owner_name || '-' }}</span>
          <span class="muted">Phone</span><span>{{ b.phone || '-' }}</span>
          <span class="muted">Email</span><span>{{ b.email || '-' }}</span>
          <span class="muted">Customer since</span><span>{{ fmtDate(b.created_at) }}</span>
          <template v-if="d.lead_id"><span class="muted">Came from lead</span><span>{{ d.lead_name }}</span></template>
        </div>
        <div class="row wrap">
          <router-link v-if="auth.can('tickets.view')" :to="{ path: '/tickets', query: { brand: id } }" class="btn btn-outline btn-sm">Tickets ({{ d.open_tickets }} open)</router-link>
          <router-link v-if="auth.can('invoices.view')" :to="{ path: '/invoices', query: { brand: id } }" class="btn btn-outline btn-sm">Invoices</router-link>
          <button v-if="auth.can('users.reset')" class="btn btn-outline btn-sm" @click="openUsers">Staff logins</button>
        </div>
      </div>

      <!-- subscription -->
      <div class="card pad stack">
        <h3>Subscription</h3>
        <div v-if="cur" class="row wrap">
          <strong class="mid">{{ cur.plan }}</strong>
          <span class="badge" :class="{ solid: cur.status === 'active', off: cur.status === 'expired' || cur.status === 'cancelled' }">{{ label(cur.status) }}</span>
          <span class="muted">{{ label(cur.billing_cycle) }} · {{ formatINR(cur.price) }} + GST</span>
        </div>
        <p v-if="cur" class="muted">{{ cur.status === 'cancelled' ? 'Cancelled. Was valid until' : 'Valid until' }} <b>{{ fmtDate(cur.ends_at) }}</b> ({{ daysText(cur.days_left) }})</p>
        <p v-else class="muted">No plan assigned yet.</p>
        <p v-if="d.max_outlets" class="small faint">Plan limits: {{ d.max_outlets }} outlet(s), {{ d.max_users }} users. In use: {{ b.outlets }} outlet(s), {{ b.users }} users.</p>
        <SubActions :brand-id="id" :brand-name="b.name" :sub-id="cur?.id" :status="cur?.status || 'none'" :plan-id="cur?.plan_id" :cycle="cur?.billing_cycle" :ends-at="cur?.ends_at" @changed="load" />
      </div>

      <!-- outlets -->
      <div class="card">
        <div class="list-head row"><span>Outlets ({{ d.outlets.length }})</span><span class="spacer" /><button v-if="auth.can('outlets.write')" class="btn btn-sm" @click="openOutlet(null)">+ Add outlet</button></div>
        <div class="list">
          <div v-for="o in d.outlets" :key="o.id" class="list-row">
            <div class="grow">
              <div class="title">{{ o.name }} <span class="muted small">({{ o.code }})</span></div>
              <div class="small muted">{{ o.city }}<span v-if="o.state_code">, {{ stateName(o.state_code) }}</span><span v-if="o.phone"> · {{ o.phone }}</span></div>
              <div class="small faint">{{ o.users }} staff assigned</div>
            </div>
            <span class="badge" :class="{ solid: o.status === 'active', off: o.status === 'closed' || o.status === 'suspended' }">{{ label(o.status) }}</span>
            <div class="actions">
              <button v-if="auth.can('outlets.write')" class="btn btn-outline btn-sm" @click="openOutlet(o)">Edit</button>
              <template v-if="auth.can('outlets.status')">
                <button v-if="o.status !== 'suspended' && o.status !== 'closed'" class="btn btn-outline btn-sm" @click="askOutlet(o, 'suspended')">Suspend</button>
                <button v-if="o.status === 'suspended' || o.status === 'closed'" class="btn btn-outline btn-sm" @click="askOutlet(o, 'active')">{{ o.status === 'closed' ? 'Reopen' : 'Activate' }}</button>
                <button v-if="o.status !== 'closed'" class="btn btn-outline btn-sm" @click="askOutlet(o, 'closed')">Close</button>
              </template>
            </div>
          </div>
        </div>
      </div>

      <!-- staff counts -->
      <div class="card pad stack">
        <h3>Staff accounts</h3>
        <p v-if="!Object.keys(d.staff_by_role).length" class="muted">No active staff.</p>
        <div class="row wrap"><span v-for="(n, r) in d.staff_by_role" :key="r" class="badge">{{ label(r) }}: {{ n }}</span></div>
      </div>

      <!-- history -->
      <div v-if="auth.can('subscriptions.view')" class="card">
        <div class="list-head">Subscription history</div>
        <div class="list">
          <div v-for="s in d.subscriptions" :key="s.id" class="list-row">
            <div class="grow">
              <div class="title">{{ s.plan }} · {{ label(s.billing_cycle) }}</div>
              <div class="small muted">{{ fmtDate(s.starts_at) }} to {{ fmtDate(s.ends_at) }}<span v-if="s.created_by"> · by {{ s.created_by }}</span></div>
            </div>
            <span class="badge" :class="{ solid: s.status === 'active', off: s.status === 'expired' || s.status === 'cancelled' }">{{ label(s.status) }}</span>
          </div>
          <p v-if="!d.subscriptions.length" class="empty">No subscriptions yet.</p>
        </div>
      </div>
    </template>

    <!-- edit brand -->
    <Modal v-if="edit" title="Edit restaurant" @close="edit = null">
      <form id="brandform" class="form-grid" @submit.prevent="saveBrand">
        <label class="field full"><span class="label">Brand name</span><input v-model="edit.name" class="input" maxlength="120" required /></label>
        <label class="field full"><span class="label">Legal name</span><input v-model="edit.legal_name" class="input" maxlength="160" /></label>
        <label class="field"><span class="label">Owner name</span><input v-model="edit.owner_name" class="input" maxlength="80" /></label>
        <label class="field"><span class="label">Phone</span><input v-model="edit.phone" class="input" type="tel" /></label>
        <label class="field full"><span class="label">Email</span><input v-model="edit.email" class="input" type="email" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="edit = null">Cancel</button><button class="btn" form="brandform" :disabled="busy">Save</button></template>
    </Modal>

    <!-- outlet form -->
    <Modal v-if="outletForm" :title="outletForm.id ? 'Edit outlet' : 'Add outlet'" @close="outletForm = null">
      <form id="outletform" class="form-grid" @submit.prevent="saveOutlet">
        <label class="field full"><span class="label">Outlet name</span><input v-model="outletForm.name" class="input" maxlength="120" required /></label>
        <label class="field"><span class="label">Code</span><input v-model="outletForm.code" class="input" maxlength="8" pattern="[A-Za-z0-9]{2,8}" :disabled="!!outletForm.id" required /></label>
        <label class="field"><span class="label">City</span><input v-model="outletForm.city" class="input" maxlength="60" required /></label>
        <label class="field"><span class="label">State</span>
          <select v-model="outletForm.state_code" class="input" required><option v-for="s in STATES" :key="s[0]" :value="s[0]">{{ s[1] }} ({{ s[0] }})</option></select>
        </label>
        <label class="field"><span class="label">Phone</span><input v-model="outletForm.phone" class="input" type="tel" /></label>
        <label class="field full"><span class="label">Address</span><input v-model="outletForm.address" class="input" maxlength="300" /></label>
        <p v-if="!outletForm.id" class="hint full">The plan allows {{ d.max_outlets ?? 0 }} outlet(s); {{ b.outlets }} in use.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="outletForm = null">Cancel</button><button class="btn" form="outletform" :disabled="busy">Save</button></template>
    </Modal>

    <!-- confirm outlet status -->
    <Modal v-if="outletStatus" :title="'Set outlet to ' + outletStatus.status" @close="outletStatus = null">
      <div class="stack">
        <p>{{ outletStatus.outlet.name }} will be marked <b>{{ outletStatus.status }}</b>. The POS applies this state.</p>
        <label class="field"><span class="label">Reason (optional)</span><input v-model="reason" class="input" maxlength="300" /></label>
      </div>
      <template #footer><button class="btn btn-outline" @click="outletStatus = null">Cancel</button><button class="btn" :disabled="busy" @click="setOutletStatus">Confirm</button></template>
    </Modal>

    <!-- confirm brand status -->
    <Modal v-if="brandConfirm !== null" :title="brandConfirm ? 'Activate restaurant' : 'Suspend restaurant'" @close="brandConfirm = null">
      <div class="stack">
        <p v-if="brandConfirm">{{ b.name }} staff will be able to sign in again.</p>
        <p v-else>All staff of <b>{{ b.name }}</b> are blocked from signing in until you activate it again.</p>
        <label class="field"><span class="label">Reason (optional)</span><input v-model="reason" class="input" maxlength="300" /></label>
      </div>
      <template #footer><button class="btn btn-outline" @click="brandConfirm = null">Cancel</button><button class="btn" :disabled="busy" @click="setBrandActive">Confirm</button></template>
    </Modal>

    <!-- restaurant staff logins -->
    <Modal v-if="users" title="Staff logins" wide @close="users = null">
      <p v-if="usersLoading" class="empty">Loading...</p>
      <p v-else-if="!users.length" class="empty">No staff accounts.</p>
      <div v-else class="list">
        <div v-for="u in users" :key="u.id" class="list-row">
          <div class="grow">
            <div class="title">{{ u.name }} <span v-if="!u.is_active" class="badge off">Disabled</span></div>
            <div class="small muted">{{ label(u.role) }} · {{ u.email || u.phone || 'PIN only' }}</div>
            <div class="small faint">Last sign in: {{ u.last_login_at ? fmtDateTime(u.last_login_at) : 'never' }}</div>
          </div>
          <div class="actions">
            <button class="btn btn-outline btn-sm" @click="resetAsk = { user: u, kind: 'password' }">Reset password</button>
            <button class="btn btn-outline btn-sm" @click="resetAsk = { user: u, kind: 'pin' }">Reset PIN</button>
          </div>
        </div>
      </div>
    </Modal>

    <ConfirmModal v-if="resetAsk" :title="'Reset ' + resetAsk.kind + '?'" :message="`Create a new random ${resetAsk.kind} for ${resetAsk.user.name} and sign them out everywhere. The old one stops working now.`" confirm-text="Reset" :busy="busy" @confirm="doReset" @close="resetAsk = null" />

    <Modal v-if="secret" :title="'New ' + secret.kind" @close="secret = null">
      <div class="stack">
        <p class="muted">Tell {{ secret.name }} this {{ secret.kind }} now. It is shown only once.</p>
        <div class="cred"><span class="muted small">{{ secret.kind === 'pin' ? 'Temporary PIN' : 'Temporary password' }}</span><div class="bold sel mono">{{ secret.temp_secret }}</div></div>
      </div>
      <template #footer><button class="btn btn-outline" @click="copy(secret.temp_secret)">Copy</button><button class="btn" @click="secret = null">Done</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.kv { display: grid; grid-template-columns: 120px 1fr; gap: 6px 12px; }
.mid { font-size: 20px; }
.cred { padding: 14px; border: 1px dashed var(--c-border-strong); border-radius: 12px; }
.sel { user-select: all; word-break: break-all; font-size: 20px; }
.mono { font-family: ui-monospace, Consolas, monospace; letter-spacing: 1px; }
</style>
