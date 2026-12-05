<script setup>
// Onboarding = the ONLY way a restaurant gets created: Lead -> Restaurant (trial). Three small steps.
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { STATES, label, copyText, fmtDate } from '@/lib/format'

const route = useRoute()
const toast = useToast()

const plans = ref([])
const leads = ref([])
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const result = ref(null)
const step = ref(1)
const more = ref(false)
const q = ref('')
const picked = ref(null)

const addNew = ref(false)
const nl = ref({ business_name: '', contact_name: '', phone: '', city: '' })

const f = ref({
  brand_name: '', legal_name: '',
  outlet_name: '', code: 'MAIN', city: '', state_code: '27', outlet_phone: '', address: '',
  owner_name: '', owner_email: '', owner_phone: '',
  plan_id: '', trial_days: 14, billing_cycle: 'monthly', business_type: 'restaurant',
})
const activePlans = computed(() => plans.value.filter((p) => p.is_active))
const plan = computed(() => plans.value.find((p) => p.id === f.value.plan_id))
const open = computed(() => {
  const t = q.value.trim().toLowerCase()
  return leads.value.filter((l) => !l.brand_id && (!t || [l.business_name, l.contact_name, l.phone, l.city].some((x) => (x || '').toLowerCase().includes(t))))
})

onMounted(async () => {
  try {
    const [p, l] = await Promise.all([api('/crm/plans'), api('/crm/leads')])
    plans.value = p
    leads.value = l
    f.value.plan_id = activePlans.value[0]?.id || ''
    const id = route.query.lead
    const hit = id && l.find((x) => x.id === id)
    if (hit && !hit.brand_id) pick(hit)
    else if (hit?.brand_id) error.value = 'This lead is already a restaurant.'
  } catch (e) { error.value = e.message } finally { loading.value = false }
})

function pick(l) {
  picked.value = l
  Object.assign(f.value, {
    brand_name: l.business_name, outlet_name: l.business_name + ' - Main', city: l.city || '',
    owner_name: l.contact_name, owner_email: l.email || '', owner_phone: l.phone, outlet_phone: l.phone,
  })
  step.value = 2
}

async function createLead() {
  busy.value = true
  try {
    const l = await api('/crm/leads', { method: 'POST', body: { ...nl.value, stage: 'demo' } })
    leads.value.unshift(l)
    addNew.value = false
    nl.value = { business_name: '', contact_name: '', phone: '', city: '' }
    pick(l)
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function submit() {
  const v = f.value
  busy.value = true
  try {
    result.value = await api('/crm/onboarding', {
      method: 'POST',
      body: {
        lead_id: picked.value.id,
        brand: { name: v.brand_name, legal_name: v.legal_name },
        outlet: { name: v.outlet_name, code: v.code, city: v.city, state_code: v.state_code, phone: v.outlet_phone, address: v.address },
        owner: { name: v.owner_name, email: v.owner_email, phone: v.owner_phone },
        business_type: v.business_type,
        plan_id: v.plan_id, trial_days: Number(v.trial_days), billing_cycle: v.billing_cycle,
      },
    })
    toast.ok('Restaurant created')
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

const adminUrl = import.meta.env.VITE_ADMIN_URL || ''
const welcome = computed(() => {
  if (!result.value) return ''
  const r = result.value
  return [
    `Hello ${f.value.owner_name}, your restaurant "${f.value.brand_name}" is ready on our POS.`,
    '',
    adminUrl ? `Login: ${adminUrl}` : '',
    `Email: ${r.owner_email}`,
    `Temporary password: ${r.temp_password}`,
    `Free trial till: ${fmtDate(r.trial_ends_at)}`,
    '',
    'Please change the password after the first login. Then, in this order:',
    '1. Add your menu (categories and items)',
    '2. Add your tables',
    '3. Create logins for cashier, waiter and kitchen',
    '4. Take one test order from table to bill',
    '',
    'Call us any time if you get stuck.',
  ].filter((x, i, a) => x !== '' || a[i - 1] !== '').join('\n')
})
async function copy(text) { toast.show((await copyText(text)) ? 'Copied' : 'Could not copy, select it by hand') }
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Onboard a restaurant</h1></div>

    <!-- DONE: credentials are shown ONCE -->
    <div v-if="result" class="stack">
      <div class="card pad stack">
        <h2>Restaurant created</h2>
        <p class="muted">The password is shown only now and cannot be looked up later (you can reset it from the restaurant page).</p>
        <div class="cred">
          <div><span class="muted small">Login email</span><div class="bold sel">{{ result.owner_email }}</div></div>
          <div><span class="muted small">Temporary password</span><div class="bold sel mono">{{ result.temp_password }}</div></div>
          <div><span class="muted small">Trial ends</span><div class="bold">{{ fmtDate(result.trial_ends_at) }}</div></div>
        </div>
      </div>
      <div class="card pad stack">
        <h3>Message for the owner</h3>
        <textarea class="input msg" readonly :value="welcome" @focus="$event.target.select()" />
        <div class="row wrap">
          <button class="btn" @click="copy(welcome)">Copy message</button>
          <button class="btn btn-outline" @click="copy(result.temp_password)">Copy password only</button>
          <span class="spacer" />
          <router-link class="btn btn-outline" :to="'/brands/' + result.brand_id">Open restaurant</router-link>
        </div>
      </div>
      <div class="card pad stack">
        <h3>What happens next</h3>
        <ol class="next">
          <li>Send the message above to the owner.</li>
          <li>The owner adds menu, tables and staff. You can watch this live on the restaurant page (Setup progress) and on the Dashboard.</li>
          <li>Before the trial ends, create an invoice and record the payment. The plan turns active only after the payment is recorded.</li>
        </ol>
      </div>
    </div>

    <p v-else-if="loading" class="empty">Loading</p>
    <div v-else-if="error && !plans.length" class="card pad error-text">{{ error }}</div>

    <template v-else>
      <p v-if="error" class="card pad error-text">{{ error }}</p>

      <div class="steps">
        <span :class="{ on: step === 1, done: step > 1 }">1. Lead</span>
        <span :class="{ on: step === 2, done: step > 2 }">2. Restaurant and owner</span>
        <span :class="{ on: step === 3 }">3. Plan and trial</span>
      </div>

      <!-- STEP 1: pick the lead -->
      <div v-if="step === 1" class="card">
        <div class="pad stack">
          <p class="muted">Every restaurant starts from a lead, so your sales numbers always match your customers. Pick the lead you are converting.</p>
          <div class="row wrap">
            <input v-model="q" class="input grow" type="search" placeholder="Search lead by name, phone, city" />
            <button class="btn btn-outline" @click="addNew = !addNew">{{ addNew ? 'Close' : '+ New lead' }}</button>
          </div>
          <form v-if="addNew" class="form-grid card pad" @submit.prevent="createLead">
            <label class="field"><span class="label">Restaurant name</span><input v-model="nl.business_name" class="input" maxlength="120" required /></label>
            <label class="field"><span class="label">Contact person</span><input v-model="nl.contact_name" class="input" maxlength="80" required /></label>
            <label class="field"><span class="label">Phone</span><input v-model="nl.phone" class="input" type="tel" inputmode="tel" required /></label>
            <label class="field"><span class="label">City</span><input v-model="nl.city" class="input" maxlength="60" /></label>
            <div class="full"><button class="btn" :disabled="busy">Save lead and continue</button></div>
          </form>
        </div>
        <p v-if="!open.length" class="empty">No open leads{{ q ? ' match' : '' }}. Add a new lead above.</p>
        <div v-else class="list">
          <div v-for="l in open" :key="l.id" class="list-row click" @click="pick(l)">
            <div class="grow">
              <div class="title">{{ l.business_name }}</div>
              <div class="small muted">{{ l.contact_name }} · {{ l.phone }}<span v-if="l.city"> · {{ l.city }}</span></div>
            </div>
            <span class="badge" :class="{ off: l.stage === 'lost' }">{{ label(l.stage) }}</span>
            <button class="btn btn-sm">Select</button>
          </div>
        </div>
      </div>

      <!-- STEP 2: restaurant + owner -->
      <form v-else-if="step === 2" class="stack" @submit.prevent="step = 3">
        <p class="card pad">Converting lead <b>{{ picked.business_name }}</b>. <a href="#" @click.prevent="step = 1">Change</a></p>
        <div class="card pad stack">
          <h3>Restaurant</h3>
          <div class="form-grid">
            <label class="field"><span class="label">Restaurant name</span><input v-model="f.brand_name" class="input" maxlength="120" required /></label>
            <label class="field"><span class="label">City</span><input v-model="f.city" class="input" maxlength="60" required /></label>
            <label class="field"><span class="label">State (for GST)</span>
              <select v-model="f.state_code" class="input" required><option v-for="s in STATES" :key="s[0]" :value="s[0]">{{ s[1] }} ({{ s[0] }})</option></select>
            </label>
          </div>
          <div><a href="#" class="small" @click.prevent="more = !more">{{ more ? 'Hide' : 'Show' }} more details (legal name, outlet name, code, address)</a></div>
          <div v-if="more" class="form-grid">
            <label class="field"><span class="label">Legal name</span><input v-model="f.legal_name" class="input" maxlength="160" /></label>
            <label class="field"><span class="label">First outlet name</span><input v-model="f.outlet_name" class="input" maxlength="120" /></label>
            <label class="field"><span class="label">Outlet code</span><input v-model="f.code" class="input" maxlength="8" pattern="[A-Za-z0-9]{2,8}" /></label>
            <label class="field"><span class="label">Outlet phone</span><input v-model="f.outlet_phone" class="input" type="tel" /></label>
            <label class="field full"><span class="label">Address</span><input v-model="f.address" class="input" maxlength="300" /></label>
          </div>
        </div>
        <div class="card pad stack">
          <h3>Owner login</h3>
          <div class="form-grid">
            <label class="field"><span class="label">Owner name</span><input v-model="f.owner_name" class="input" maxlength="80" required /></label>
            <label class="field"><span class="label">Owner phone</span><input v-model="f.owner_phone" class="input" type="tel" inputmode="tel" required /></label>
            <label class="field full"><span class="label">Owner email (used to sign in)</span><input v-model="f.owner_email" class="input" type="email" required /><span class="hint">A random temporary password is generated</span></label>
          </div>
        </div>
        <div class="row"><button type="button" class="btn btn-outline" @click="step = 1">Back</button><button class="btn">Next</button></div>
      </form>

      <!-- STEP 3: plan -->
      <form v-else class="stack" @submit.prevent="submit">
        <div class="card pad stack">
          <h3>Business type and plan</h3>
          <div class="form-grid">
            <label class="field full"><span class="label">What kind of business is this?</span>
              <select v-model="f.business_type" class="input" required>
                <option value="restaurant">Restaurant / Hotel (tables, KOT)</option>
                <option value="kirana">Kirana / Shop (counter billing, barcode)</option>
              </select>
              <span class="hint">Fix this now. Features like barcode scanning exist only for Kirana / Shop, and only when the plan includes them.</span>
            </label>
            <label class="field"><span class="label">Plan</span>
              <select v-model="f.plan_id" class="input" required>
                <option v-for="p in activePlans" :key="p.id" :value="p.id">{{ p.name }} - {{ formatINR(p.price_monthly) }}/month</option>
              </select>
            </label>
            <label class="field"><span class="label">Free trial (days)</span><input v-model.number="f.trial_days" class="input" type="number" min="1" max="90" required /></label>
            <label class="field"><span class="label">Billing after trial</span>
              <select v-model="f.billing_cycle" class="input"><option value="monthly">Monthly</option><option value="yearly">Yearly</option></select>
            </label>
          </div>
          <p v-if="plan" class="muted small">Up to {{ plan.max_outlets }} outlet(s) and {{ plan.max_users }} users.</p>
        </div>
        <div class="card pad stack">
          <h3>Summary</h3>
          <div class="sum">
            <span class="muted">Restaurant</span><span>{{ f.brand_name }} · {{ f.city }}</span>
            <span class="muted">Owner</span><span>{{ f.owner_name }} · {{ f.owner_phone }}</span>
            <span class="muted">Login</span><span>{{ f.owner_email }}</span>
            <span class="muted">Lead</span><span>{{ picked.business_name }} moves to Trial</span>
          </div>
        </div>
        <div class="row"><button type="button" class="btn btn-outline" @click="step = 2">Back</button><button class="btn btn-lg" :disabled="busy || !f.plan_id">{{ busy ? 'Creating' : 'Create restaurant' }}</button></div>
      </form>
    </template>
  </div>
</template>

<style scoped>
.cred { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 16px; padding: 16px; border: 1px dashed var(--c-border-strong); border-radius: 12px; }
.sel { user-select: all; word-break: break-all; font-size: 16px; }
.mono { font-family: ui-monospace, Consolas, monospace; letter-spacing: .5px; }
.msg { min-height: 260px; font-family: inherit; line-height: 1.5; }
.next { margin: 0; padding-left: 20px; display: grid; gap: 8px; }
.steps { display: flex; gap: 8px; flex-wrap: wrap; }
.steps span { padding: 8px 12px; border-radius: 999px; border: 1px solid var(--c-border); color: var(--c-text-muted); font-size: 13px; font-weight: 600; }
.steps .on { background: var(--c-active); color: var(--c-on-active); border-color: transparent; }
.steps .done { color: var(--c-text); }
.click { cursor: pointer; }
.sum { display: grid; grid-template-columns: 100px 1fr; gap: 8px 12px; }
</style>
