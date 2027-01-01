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
import Icon from '@/components/Icon.vue'

const route = useRoute()
const toast = useToast()
const auth = useAuth()
const id = route.params.id

const d = ref(null)
const loading = ref(true)
const error = ref('')
const busy = ref(false)

const act = ref(null)
const ov = ref(null) // plan, billing, modules and role access in one answer
async function load() {
  try { d.value = await api(`/crm/brands/${id}`); error.value = '' } catch (e) { error.value = e.message } finally { loading.value = false }
  try { act.value = await api(`/crm/brands/${id}/activation`) } catch { act.value = null }
  try { ov.value = await api(`/crm/brands/${id}/overview`) } catch { ov.value = null }
}
const ACCESS = { ok: 'Access: working', grace: 'Access: in grace period', blocked: 'Access: BLOCKED', open: 'Access: no plan, unrestricted' }
const BILLING = {
  paid_up: 'Paid up', trial: 'On free trial', trial_no_invoice: 'Trial, no invoice yet', active_no_invoice: 'Active, no invoice',
  payment_pending: 'Payment pending', overdue: 'Overdue', renew: 'Needs renewal', no_plan: 'No plan',
}
const openRole = ref('')
onMounted(load)

const b = computed(() => d.value?.brand)
const cur = computed(() => (d.value?.subscriptions || []).find((s) => s.status !== 'cancelled') || d.value?.subscriptions?.[0] || null)
const stateName = (s) => STATES.find((x) => x[0] === s)?.[1] || s

// ----- brand edit
const edit = ref(null)
const openEdit = () => { edit.value = { name: b.value.name, legal_name: d.value.legal_name, owner_name: b.value.owner_name, phone: b.value.phone, email: b.value.email, show_food_type: d.value.show_food_type !== false, business_type: d.value.business_type || 'restaurant' } }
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

// ----- bill deletion & resequencing (a separate, more sensitive switch than ordinary brand edits)
const billResequenceConfirm = ref(null) // true/false while confirming, else null
async function setBillResequencing() {
  busy.value = true
  try {
    await api(`/crm/brands/${id}/bill-resequencing`, { method: 'POST', body: { enabled: billResequenceConfirm.value } })
    toast.ok(billResequenceConfirm.value ? 'Bill resequencing turned on for this restaurant' : 'Bill resequencing turned off for this restaurant')
    billResequenceConfirm.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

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
    <p v-if="loading" class="empty">Loading</p>
    <div v-else-if="error" class="card pad stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>

    <template v-else-if="d">
      <div class="card pad stack">
        <div class="row wrap">
          <h1>{{ b.name }}</h1>
          <span class="badge" :class="b.is_active ? 'solid' : 'off'">{{ b.is_active ? 'Active' : 'Suspended' }}</span>
          <span class="badge">{{ d.business_type === 'kirana' ? 'Kirana / Shop' : 'Restaurant / Hotel' }}</span>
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

      <!-- can this tenant use the POS right now, and why -->
      <div v-if="ov" class="card pad banner" :class="'st-' + ov.access.state">
        <strong>{{ ACCESS[ov.access.state] }}</strong>
        <span>{{ ov.access.reason }}</span>
      </div>

      <!-- billing: invoices and what is owed -->
      <div v-if="ov && auth.can('invoices.view')" class="card pad stack">
        <div class="row wrap">
          <h3>Billing</h3>
          <span class="badge" :class="{ solid: ov.billing.state === 'paid_up', off: ['overdue', 'renew'].includes(ov.billing.state) }">{{ BILLING[ov.billing.state] }}</span>
          <span class="spacer" />
          <router-link :to="{ path: '/invoices', query: { brand: id } }" class="btn btn-outline btn-sm">All invoices ({{ ov.billing.invoice_count }})</router-link>
        </div>
        <p>{{ ov.billing.next_action }}</p>
        <div class="tiles">
          <div class="tile"><span class="muted small">Invoices</span><strong>{{ ov.billing.invoice_count }}</strong></div>
          <div class="tile"><span class="muted small">Waiting for payment</span><strong>{{ formatINR(ov.billing.amount_due) }}</strong><span class="faint small">{{ ov.billing.unpaid }} invoice(s)<template v-if="ov.billing.overdue">, {{ ov.billing.overdue }} overdue</template></span></div>
          <div class="tile"><span class="muted small">Paid so far</span><strong>{{ formatINR(ov.billing.paid_total) }}</strong></div>
          <div class="tile"><span class="muted small">Last payment</span><strong>{{ ov.billing.last_payment_at ? fmtDate(ov.billing.last_payment_at) : 'None' }}</strong></div>
        </div>
        <div v-if="ov.billing.recent.length" class="list">
          <router-link v-for="i in ov.billing.recent" :key="i.id" :to="'/invoices/' + i.id" class="list-row rowlink">
            <div class="grow">
              <div class="title">{{ i.invoice_no }}</div>
              <div class="small muted">{{ i.description }} · issued {{ fmtDate(i.issued_on) }} · due {{ fmtDate(i.due_on) }}</div>
            </div>
            <div class="right small"><div class="bold">{{ formatINR(i.total) }}</div><div v-if="i.paid && i.paid < i.total" class="muted">paid {{ formatINR(i.paid) }}</div></div>
            <span class="badge" :class="{ solid: i.status === 'paid', off: i.status === 'void' || i.overdue }">{{ i.overdue ? 'Overdue' : label(i.status) }}</span>
          </router-link>
        </div>
        <p v-else class="muted small">No invoice has been created for this restaurant.</p>
      </div>

      <!-- modules the plan gives -->
      <div v-if="ov" class="card pad stack">
        <div class="row wrap"><h3>Modules</h3><span class="muted small">What this plan switches on for the tenant</span></div>
        <div class="mods">
          <div v-for="m in ov.modules" :key="m.label" class="mod" :class="{ off: !m.on }">
            <span class="tick" :class="{ ok: m.on }"><Icon :name="m.on ? 'check' : 'x'" :size="14" /></span>
            <div class="grow">
              <div class="bold">{{ m.label }}</div>
              <div v-if="m.note" class="small faint">{{ m.note }}</div>
            </div>
            <span v-if="!m.core && !m.enforced" class="badge">Not enforced</span>
            <span v-else-if="!m.core" class="badge">{{ m.on ? 'On' : 'Off' }}</span>
          </div>
        </div>
      </div>

      <!-- bill deletion & resequencing: separate, more sensitive than the modules above -->
      <div v-if="auth.can('brands.bill_resequencing')" class="card pad stack">
        <div class="row wrap">
          <h3>Bill deletion & resequencing</h3>
          <span class="badge" :class="{ solid: d.bill_resequencing_enabled }">{{ d.bill_resequencing_enabled ? 'On' : 'Off' }}</span>
          <span class="spacer" />
          <button v-if="d.bill_resequencing_enabled" class="btn btn-outline btn-sm" @click="billResequenceConfirm = false">Turn off</button>
          <button v-else class="btn btn-sm" @click="billResequenceConfirm = true">Turn on</button>
        </div>
        <p class="small muted">Lets the owner delete an eligible bill and renumber (backfill) the restaurant's internal bill sequence. Off by default for every restaurant; the legal tax invoice number is never changed by this. Turning it on here affects only {{ b.name }}.</p>
      </div>

      <!-- who can do what -->
      <div v-if="ov" class="card">
        <div class="list-head">Who can use what (roles are fixed for every restaurant)</div>
        <div class="list">
          <div v-for="r in ov.roles" :key="r.code" class="list-row col">
            <div class="row wrap click" @click="openRole = openRole === r.code ? '' : r.code">
              <div class="grow">
                <div class="title">{{ r.name }}</div>
                <div class="small muted">Signs in to the {{ r.app }} · {{ r.active_users }} active login(s)</div>
              </div>
              <span class="badge">{{ r.perms.filter((p) => !p.blocked).length }} of {{ r.perms.length }} allowed</span>
              <span class="faint"><Icon :name="openRole === r.code ? 'up' : 'down'" /></span>
            </div>
            <div v-if="openRole === r.code" class="chips">
              <span v-for="p in r.perms" :key="p.code" class="chip" :class="{ blocked: p.blocked }" :title="p.why">{{ p.label }}</span>
              <span v-if="!r.perms.length" class="muted small">No extra permissions.</span>
            </div>
          </div>
        </div>
      </div>

      <!-- setup progress: read from the restaurant's real data, nobody types it -->
      <div v-if="act" class="card pad stack">
        <div class="row wrap">
          <h3>Setup progress</h3>
          <span class="badge" :class="{ solid: act.complete }">{{ act.done }} of {{ act.total }} done</span>
          <span class="spacer" />
          <span class="small muted">
            <template v-if="act.last_order_at">Last order {{ fmtDateTime(act.last_order_at) }} · {{ act.paid_orders_7d }} paid orders in 7 days</template>
            <template v-else>No orders yet</template>
          </span>
        </div>
        <div class="bar"><span :style="{ width: (act.done / act.total) * 100 + '%' }" /></div>
        <div class="steps">
          <div v-for="s in act.steps" :key="s.key" class="step" :class="{ ok: s.done }">
            <span class="tick"><Icon v-if="s.done" name="check" :size="14" /></span>
            <div class="grow">
              <div class="bold">{{ s.label }}</div>
              <div class="small muted">{{ s.detail }}</div>
              <div v-if="!s.done" class="small faint">{{ s.hint }}</div>
            </div>
          </div>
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
        <p v-if="ov?.access.until" class="muted">Staff can work until <b>{{ fmtDate(ov.access.until) }}</b> (plan end + {{ ov.access.grace_days }} day grace).</p>
        <div v-if="ov?.seats" class="seats">
          <div class="row wrap">
            <strong>Users</strong>
            <span class="badge" :class="{ off: ov.seats.used >= ov.seats.allowed }">{{ ov.seats.used }} of {{ ov.seats.allowed }} used</span>
            <span class="muted small">{{ ov.seats.included }} in the plan<template v-if="ov.seats.extra"> + {{ ov.seats.extra }} extra</template></span>
          </div>
          <p v-if="ov.seats.extra" class="small muted">Extra users cost {{ formatINR(ov.seats.extra_cost) }} per {{ cur?.billing_cycle === 'yearly' ? 'year' : 'month' }} ({{ ov.seats.extra }} x {{ formatINR(ov.seats.extra_price) }}). Next renewal: {{ formatINR(ov.seats.renewal_before_gst) }} + GST.</p>
          <p v-else-if="!ov.seats.offered" class="small faint">This plan does not sell extra users. Set a price on the Plans page to allow it.</p>
          <p v-if="ov.seats.used >= ov.seats.allowed" class="small">The limit is full, the owner cannot create more logins. Use "Extra users" below to add some.</p>
        </div>
        <p v-if="d.max_outlets" class="small faint">Outlets: {{ b.outlets }} of {{ d.max_outlets }} used.</p>
        <SubActions :brand-id="id" :brand-name="b.name" :sub-id="cur?.id" :status="cur?.status || 'none'" :plan-id="cur?.plan_id" :cycle="cur?.billing_cycle" :ends-at="cur?.ends_at" :extra-users="ov?.seats?.extra || 0" @changed="load" />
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
          <p v-if="!d.subscriptions.length" class="empty">No subscriptions yet</p>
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
        <label class="field full"><span class="label">Business type</span>
          <select v-model="edit.business_type" class="input">
            <option value="restaurant">Restaurant / Hotel</option>
            <option value="kirana">Kirana / Shop</option>
          </select>
          <span class="hint">Kirana / Shop can use barcode scanning when its plan includes it. Hotels never see it.</span>
        </label>
        <label class="row full"><span class="switch"><input type="checkbox" v-model="edit.show_food_type" /><span /></span><span><b>Show veg / non-veg marks on the QR menu</b><br /><span class="small muted">Off for a pure-veg restaurant: guests will not see any veg or non-veg mark or the Veg-only filter.</span></span></label>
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
        <p v-if="!outletForm.id" class="hint full">The plan allows {{ d.max_outlets ?? 0 }} outlet(s); {{ b.outlets }} in use</p>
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

    <!-- confirm bill resequencing switch -->
    <Modal v-if="billResequenceConfirm !== null" :title="(billResequenceConfirm ? 'Turn on' : 'Turn off') + ' bill resequencing'" @close="billResequenceConfirm = null">
      <div class="stack">
        <p v-if="billResequenceConfirm">{{ b.name }}'s owner will be able to delete an eligible bill and run backfill to renumber the restaurant's internal bill sequence. The legal tax invoice number is never changed. This affects only this restaurant.</p>
        <p v-else>{{ b.name }}'s owner loses access to bill deletion and resequencing. Numbers already assigned are kept as they are.</p>
      </div>
      <template #footer><button class="btn btn-outline" @click="billResequenceConfirm = null">Cancel</button><button class="btn" :disabled="busy" @click="setBillResequencing">Confirm</button></template>
    </Modal>

    <!-- restaurant staff logins -->
    <Modal v-if="users" title="Staff logins" wide @close="users = null">
      <p v-if="usersLoading" class="empty">Loading</p>
      <p v-else-if="!users.length" class="empty">No staff accounts</p>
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
.seats { display: grid; gap: 4px; padding: 12px; border: 1px solid var(--c-border); border-radius: 10px; }
.banner { display: flex; gap: 12px; align-items: baseline; flex-wrap: wrap; }
.banner.st-blocked { background: var(--c-active); color: var(--c-on-active); }
.banner.st-grace { border: 1px solid var(--c-border-strong); }
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 12px; }
.tile { display: flex; flex-direction: column; gap: 2px; padding: 12px; border: 1px solid var(--c-border); border-radius: 10px; }
.tile strong { font-size: 18px; }
.mods { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 12px; }
.mod { display: flex; gap: 12px; align-items: flex-start; padding: 12px; border: 1px solid var(--c-border); border-radius: 10px; }
.mod.off { opacity: .6; }
.mod .tick { flex: 0 0 24px; height: 24px; border-radius: 50%; border: 1px solid var(--c-border-strong); display: inline-flex; align-items: center; justify-content: center; }
.mod .tick.ok { background: var(--c-primary); border-color: var(--c-primary); color: var(--c-on-primary); }
.col { flex-direction: column; align-items: stretch; gap: 8px; }
.click { cursor: pointer; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chip { padding: 4px 12px; border-radius: 999px; border: 1px solid var(--c-border-strong); font-size: 13px; }
.chip.blocked { text-decoration: line-through; opacity: .55; }
.bar { height: 8px; border-radius: 4px; background: var(--c-secondary); overflow: hidden; }
.bar span { display: block; height: 100%; background: var(--c-primary); }
.steps { display: grid; gap: 12px; }
.step { display: flex; gap: 12px; align-items: flex-start; }
.tick { flex: 0 0 24px; height: 24px; border-radius: 50%; border: 1px solid var(--c-border-strong); display: inline-flex; align-items: center; justify-content: center; }
.step.ok .tick { background: var(--c-primary); border-color: var(--c-primary); color: var(--c-on-primary, var(--c-surface)); }
.kv { display: grid; grid-template-columns: 120px 1fr; gap: 8px 12px; }
.mid { font-size: 20px; }
.cred { padding: 16px; border: 1px dashed var(--c-border-strong); border-radius: 12px; }
.sel { user-select: all; word-break: break-all; font-size: 20px; }
.mono { font-family: ui-monospace, Consolas, monospace; letter-spacing: .5px; }
</style>
