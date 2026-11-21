<script setup>
// Subscription buttons + dialogs for one restaurant. Each button only shows when the CRM role may use it
// (the server checks the same rules again).
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { fmtDate } from '@/lib/format'

const props = defineProps({
  brandId: { type: String, required: true },
  brandName: String,
  subId: String,
  status: String, // trial | active | expired | cancelled | none
  planId: String,
  cycle: String,
  endsAt: String,
  extraUsers: { type: Number, default: 0 },
  small: Boolean,
})
const emit = defineEmits(['changed'])

const auth = useAuth()
const toast = useToast()
const router = useRouter()
const busy = ref(false)
const modal = ref('') // assign | change | renew | extend | cancel
const plans = ref([])
const f = ref({})

const live = computed(() => props.subId && props.status !== 'cancelled')
const canPaid = computed(() => auth.can('subscriptions.write'))
const canTrial = computed(() => auth.can('subscriptions.trial') || canPaid.value)
const canInvoice = computed(() => auth.can('invoices.write'))
const activePlans = computed(() => plans.value.filter((p) => p.is_active))
const priceOf = (p, cycle) => (cycle === 'yearly' ? p.price_yearly : p.price_monthly)

async function loadPlans() {
  if (plans.value.length || !auth.can('plans.view')) return
  try { plans.value = await api('/crm/plans') } catch (e) { toast.error(e.message) }
}
async function open(kind) {
  if (kind === 'assign' || kind === 'change') await loadPlans()
  if (kind === 'assign') f.value = { plan_id: activePlans.value[0]?.id || '', billing_cycle: 'monthly', status: canPaid.value ? 'active' : 'trial', trial_days: 14, invoice: false }
  if (kind === 'change') f.value = { plan_id: props.planId || activePlans.value[0]?.id || '', billing_cycle: props.cycle || 'monthly' }
  if (kind === 'renew') f.value = { invoice: canInvoice.value }
  if (kind === 'extend') f.value = { days: 7, reason: '' }
  if (kind === 'seats') { f.value = { extra: props.extraUsers }; pv.value = null }
  modal.value = kind
}

// extra users: ask the server what it would cost before saving
const pv = ref(null)
let pvTimer
function previewSeats() {
  clearTimeout(pvTimer)
  pv.value = null
  const n = Number(f.value.extra)
  if (!Number.isInteger(n) || n < 0 || n > 1000 || n === props.extraUsers) return
  pvTimer = setTimeout(async () => {
    try { pv.value = await api(`/crm/subscriptions/${props.subId}/extra-users`, { method: 'POST', body: { extra_users: n, preview: true } }) }
    catch (e) { pv.value = { error: e.message } }
  }, 300)
}
const saveSeats = () => run(`/crm/subscriptions/${props.subId}/extra-users`, { extra_users: Number(f.value.extra) }, 'Extra users updated', goInvoice)

async function run(path, body, okText, after) {
  busy.value = true
  try {
    const res = await api(path, { method: 'POST', body })
    toast.ok(okText)
    modal.value = ''
    emit('changed')
    if (after) after(res)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const goInvoice = (res) => { if (res?.invoice_id) router.push('/invoices/' + res.invoice_id) }

const assign = () => run(`/crm/brands/${props.brandId}/subscriptions`, {
  plan_id: f.value.plan_id, billing_cycle: f.value.billing_cycle, status: f.value.status,
  trial_days: Number(f.value.trial_days) || 14, invoice: f.value.status === 'active' && f.value.invoice,
}, 'Plan assigned', goInvoice)
const change = () => run(`/crm/subscriptions/${props.subId}/change-plan`, { plan_id: f.value.plan_id, billing_cycle: f.value.billing_cycle }, 'Plan changed')
const renew = () => run(`/crm/subscriptions/${props.subId}/renew`, { invoice: !!f.value.invoice }, 'Subscription renewed', goInvoice)
const extend = () => run(`/crm/subscriptions/${props.subId}/extend`, { days: Number(f.value.days), reason: f.value.reason }, 'Extended')
const cancel = () => run(`/crm/subscriptions/${props.subId}/cancel`, { reason: '' }, 'Subscription cancelled')
async function invoice() {
  busy.value = true
  try {
    const res = await api('/crm/invoices', { method: 'POST', body: { subscription_id: props.subId } })
    toast.ok('Invoice ' + res.invoice_no + ' created')
    router.push('/invoices/' + res.id)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="row wrap">
    <button v-if="canTrial" class="btn btn-outline" :class="{ 'btn-sm': small }" @click="open('assign')">{{ live ? 'New plan' : 'Assign plan' }}</button>
    <template v-if="live">
      <button v-if="canPaid" class="btn btn-outline" :class="{ 'btn-sm': small }" @click="open('change')">Change plan</button>
      <button v-if="canPaid" class="btn btn-outline" :class="{ 'btn-sm': small }" @click="open('renew')">Renew</button>
      <button v-if="auth.can('subscriptions.extend')" class="btn btn-outline" :class="{ 'btn-sm': small }" @click="open('extend')">Extend</button>
      <button v-if="canPaid" class="btn btn-outline" :class="{ 'btn-sm': small }" @click="open('seats')">Extra users</button>
      <button v-if="canInvoice" class="btn btn-outline" :class="{ 'btn-sm': small }" :disabled="busy" @click="invoice">Invoice</button>
      <button v-if="canPaid" class="btn btn-outline" :class="{ 'btn-sm': small }" @click="modal = 'cancel'">Cancel</button>
    </template>

    <Modal v-if="modal === 'assign'" :title="'Assign plan' + (brandName ? ' - ' + brandName : '')" @close="modal = ''">
      <form id="subform" class="stack" @submit.prevent="assign">
        <p v-if="live" class="hint">This replaces the current subscription (it stays in the history as cancelled).</p>
        <label class="field"><span class="label">Plan</span>
          <select v-model="f.plan_id" class="input" required>
            <option v-for="p in activePlans" :key="p.id" :value="p.id">{{ p.name }} - {{ formatINR(priceOf(p, f.billing_cycle)) }}/{{ f.billing_cycle === 'yearly' ? 'year' : 'month' }}</option>
          </select>
        </label>
        <label class="field"><span class="label">Billing cycle</span>
          <select v-model="f.billing_cycle" class="input"><option value="monthly">Monthly</option><option value="yearly">Yearly</option></select>
        </label>
        <label class="field"><span class="label">Type</span>
          <select v-model="f.status" class="input">
            <option value="trial">Free trial</option>
            <option v-if="canPaid" value="active">Paid (active now)</option>
          </select>
        </label>
        <label v-if="f.status === 'trial'" class="field"><span class="label">Trial days</span><input v-model.number="f.trial_days" class="input" type="number" min="1" max="90" /></label>
        <label v-if="f.status === 'active' && canInvoice" class="check"><input v-model="f.invoice" type="checkbox" /><span>Also create an invoice</span></label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="modal = ''">Cancel</button>
        <button class="btn" form="subform" :disabled="busy || !f.plan_id">Assign</button>
      </template>
    </Modal>

    <Modal v-if="modal === 'change'" title="Change plan" @close="modal = ''">
      <form id="chform" class="stack" @submit.prevent="change">
        <label class="field"><span class="label">New plan</span>
          <select v-model="f.plan_id" class="input" required>
            <option v-for="p in activePlans" :key="p.id" :value="p.id">{{ p.name }} - {{ formatINR(priceOf(p, f.billing_cycle)) }}</option>
          </select>
        </label>
        <label class="field"><span class="label">Billing cycle</span>
          <select v-model="f.billing_cycle" class="input"><option value="monthly">Monthly</option><option value="yearly">Yearly</option></select>
        </label>
        <p class="hint">The end date ({{ fmtDate(endsAt) }}) does not change. The server refuses a plan that is too small for the restaurant's outlets or users.</p>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="modal = ''">Cancel</button>
        <button class="btn" form="chform" :disabled="busy">Change plan</button>
      </template>
    </Modal>

    <Modal v-if="modal === 'renew'" title="Renew subscription" @close="modal = ''">
      <form id="rnform" class="stack" @submit.prevent="renew">
        <p>Adds one {{ cycle === 'yearly' ? 'year' : 'month' }} and marks the subscription active. Current end date: <b>{{ fmtDate(endsAt) }}</b>.</p>
        <label v-if="canInvoice" class="check"><input v-model="f.invoice" type="checkbox" /><span>Also create an invoice for this renewal</span></label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="modal = ''">Cancel</button>
        <button class="btn" form="rnform" :disabled="busy">Renew</button>
      </template>
    </Modal>

    <Modal v-if="modal === 'extend'" title="Extend by days" @close="modal = ''">
      <form id="exform" class="stack" @submit.prevent="extend">
        <label class="field"><span class="label">Days to add</span><input v-model.number="f.days" class="input" type="number" min="1" max="365" required /></label>
        <label class="field"><span class="label">Reason</span><input v-model="f.reason" class="input" maxlength="300" placeholder="Why is the extension given?" /></label>
        <p class="hint">Counted from the current end date ({{ fmtDate(endsAt) }}), or from today if it already ended.</p>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="modal = ''">Cancel</button>
        <button class="btn" form="exform" :disabled="busy">Extend</button>
      </template>
    </Modal>

    <Modal v-if="modal === 'seats'" title="Extra users" @close="modal = ''">
      <form id="seform" class="stack" @submit.prevent="saveSeats">
        <p class="muted">Users above the plan's limit are sold one by one. Right now this restaurant has <b>{{ extraUsers }}</b> extra user(s).</p>
        <label class="field"><span class="label">Total extra users</span><input v-model.number="f.extra" class="input" type="number" min="0" max="1000" required @input="previewSeats" /></label>
        <div v-if="pv" class="quote">
          <p v-if="pv.error" class="error-text">{{ pv.error }}</p>
          <template v-else>
            <p>Allowed users become <b>{{ pv.allowed_users }}</b> ({{ pv.delta > 0 ? '+' : '' }}{{ pv.delta }}). {{ formatINR(pv.per_user) }} per extra user each {{ cycle === 'yearly' ? 'year' : 'month' }}.</p>
            <p v-if="pv.total > 0" class="bold">Invoice now: {{ formatINR(pv.charge) }} + GST {{ formatINR(pv.tax) }} = {{ formatINR(pv.total) }}</p>
            <p class="muted small">{{ pv.note }}</p>
          </template>
        </div>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="modal = ''">Cancel</button>
        <button class="btn" form="seform" :disabled="busy || !pv || pv.error">{{ pv && pv.total > 0 ? 'Add and create invoice' : 'Save' }}</button>
      </template>
    </Modal>

    <ConfirmModal v-if="modal === 'cancel'" title="Cancel subscription?" :message="`Cancel the subscription of ${brandName || 'this restaurant'}? They will lose access when the POS checks it.`" confirm-text="Cancel subscription" :busy="busy" @confirm="cancel" @close="modal = ''" />
  </div>
</template>

<style scoped>
.quote { padding: 12px; border: 1px dashed var(--c-border-strong); border-radius: 10px; display: grid; gap: 6px; }
</style>
