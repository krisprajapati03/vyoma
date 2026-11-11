<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import { STATES, copyText, fmtDate } from '@/lib/format'

const route = useRoute()
const toast = useToast()
const auth = useAuth()

const plans = ref([])
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const result = ref(null)
const leadName = ref('')

const f = ref({
  lead_id: '', brand_name: '', legal_name: '',
  outlet_name: '', code: 'MAIN', city: '', state_code: '27', outlet_phone: '', address: '',
  owner_name: '', owner_email: '', owner_phone: '',
  plan_id: '', trial_days: 14, billing_cycle: 'monthly',
})
const activePlans = computed(() => plans.value.filter((p) => p.is_active))
const plan = computed(() => plans.value.find((p) => p.id === f.value.plan_id))

onMounted(async () => {
  try {
    plans.value = await api('/crm/plans')
    f.value.plan_id = activePlans.value[0]?.id || ''
    const lead = route.query.lead
    if (lead && auth.can('leads.view')) {
      const d = await api(`/crm/leads/${lead}`)
      const l = d.lead
      if (l.brand_id) { error.value = 'This lead was already converted to a restaurant.' } else {
        leadName.value = l.business_name
        Object.assign(f.value, {
          lead_id: l.id, brand_name: l.business_name, outlet_name: l.business_name + ' - Main', city: l.city,
          owner_name: l.contact_name, owner_email: l.email, owner_phone: l.phone, outlet_phone: l.phone,
        })
      }
    }
  } catch (e) { error.value = e.message } finally { loading.value = false }
})

async function submit() {
  const v = f.value
  busy.value = true
  try {
    result.value = await api('/crm/onboarding', {
      method: 'POST',
      body: {
        lead_id: v.lead_id || '',
        brand: { name: v.brand_name, legal_name: v.legal_name },
        outlet: { name: v.outlet_name, code: v.code, city: v.city, state_code: v.state_code, phone: v.outlet_phone, address: v.address },
        owner: { name: v.owner_name, email: v.owner_email, phone: v.owner_phone },
        plan_id: v.plan_id, trial_days: Number(v.trial_days), billing_cycle: v.billing_cycle,
      },
    })
    toast.ok('Restaurant created')
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function copy(text) { toast.show((await copyText(text)) ? 'Copied' : 'Could not copy, select it by hand') }
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Onboard a restaurant</h1></div>

    <!-- result: the temporary password is shown ONCE -->
    <div v-if="result" class="card pad stack">
      <h2>Restaurant created</h2>
      <p class="muted">Give these login details to the owner. The password is shown only now and cannot be looked up later (you can reset it from the restaurant page).</p>
      <div class="cred">
        <div><span class="muted small">Login email</span><div class="bold sel">{{ result.owner_email }}</div></div>
        <div><span class="muted small">Temporary password</span><div class="bold sel mono">{{ result.temp_password }}</div></div>
        <div><span class="muted small">Trial ends</span><div class="bold">{{ fmtDate(result.trial_ends_at) }}</div></div>
      </div>
      <div class="row wrap">
        <button class="btn btn-outline" @click="copy(result.temp_password)">Copy password</button>
        <button class="btn btn-outline" @click="copy(`Email: ${result.owner_email}\nPassword: ${result.temp_password}`)">Copy both</button>
        <span class="spacer" />
        <router-link class="btn" :to="'/brands/' + result.brand_id">Open restaurant</router-link>
      </div>
    </div>

    <p v-else-if="loading" class="empty">Loading...</p>
    <div v-else-if="error && !plans.length" class="card pad error-text">{{ error }}</div>

    <form v-else class="stack" @submit.prevent="submit">
      <p v-if="error" class="card pad error-text">{{ error }}</p>
      <p v-if="leadName" class="card pad">Converting lead <b>{{ leadName }}</b>. It moves to the Trial stage and is linked to the new restaurant.</p>

      <div class="card pad stack">
        <h3>Restaurant</h3>
        <div class="form-grid">
          <label class="field"><span class="label">Brand name</span><input v-model="f.brand_name" class="input" maxlength="120" required /></label>
          <label class="field"><span class="label">Legal name (optional)</span><input v-model="f.legal_name" class="input" maxlength="160" /></label>
        </div>
      </div>

      <div class="card pad stack">
        <h3>First outlet</h3>
        <div class="form-grid">
          <label class="field"><span class="label">Outlet name</span><input v-model="f.outlet_name" class="input" maxlength="120" required /></label>
          <label class="field"><span class="label">Outlet code</span><input v-model="f.code" class="input" maxlength="8" pattern="[A-Za-z0-9]{2,8}" required /><span class="hint">Short, for example MAIN.</span></label>
          <label class="field"><span class="label">City</span><input v-model="f.city" class="input" maxlength="60" required /></label>
          <label class="field"><span class="label">State</span>
            <select v-model="f.state_code" class="input" required><option v-for="s in STATES" :key="s[0]" :value="s[0]">{{ s[1] }} ({{ s[0] }})</option></select>
          </label>
          <label class="field"><span class="label">Outlet phone (optional)</span><input v-model="f.outlet_phone" class="input" type="tel" /></label>
          <label class="field"><span class="label">Address (optional)</span><input v-model="f.address" class="input" maxlength="300" /></label>
        </div>
      </div>

      <div class="card pad stack">
        <h3>Owner login</h3>
        <div class="form-grid">
          <label class="field"><span class="label">Owner name</span><input v-model="f.owner_name" class="input" maxlength="80" required /></label>
          <label class="field"><span class="label">Owner phone</span><input v-model="f.owner_phone" class="input" type="tel" inputmode="tel" required /></label>
          <label class="field full"><span class="label">Owner email (used to sign in)</span><input v-model="f.owner_email" class="input" type="email" required /><span class="hint">A random temporary password is generated for the owner.</span></label>
        </div>
      </div>

      <div class="card pad stack">
        <h3>Plan and trial</h3>
        <div class="form-grid">
          <label class="field"><span class="label">Plan</span>
            <select v-model="f.plan_id" class="input" required>
              <option v-for="p in activePlans" :key="p.id" :value="p.id">{{ p.name }} - {{ formatINR(p.price_monthly) }}/month</option>
            </select>
          </label>
          <label class="field"><span class="label">Trial days</span><input v-model.number="f.trial_days" class="input" type="number" min="1" max="90" required /></label>
          <label class="field"><span class="label">Billing after trial</span>
            <select v-model="f.billing_cycle" class="input"><option value="monthly">Monthly</option><option value="yearly">Yearly</option></select>
          </label>
        </div>
        <p v-if="plan" class="muted small">Up to {{ plan.max_outlets }} outlet(s) and {{ plan.max_users }} users.</p>
      </div>

      <div><button class="btn btn-lg" :disabled="busy || !f.plan_id">{{ busy ? 'Creating...' : 'Create restaurant' }}</button></div>
    </form>
  </div>
</template>

<style scoped>
.cred { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 14px; padding: 14px; border: 1px dashed var(--c-border-strong); border-radius: 12px; }
.sel { user-select: all; word-break: break-all; font-size: 16px; }
.mono { font-family: ui-monospace, Consolas, monospace; letter-spacing: .5px; }
</style>
