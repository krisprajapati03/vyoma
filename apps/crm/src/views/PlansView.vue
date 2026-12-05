<script setup>
// A plan is a bundle of modules. Billing and POS is always in; every other module is a switch the POS really enforces.
// The module price list only SUGGESTS the plan price, you can still type any price.
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import Icon from '@/components/Icon.vue'

const auth = useAuth()
const toast = useToast()
const canWrite = computed(() => auth.can('plans.write'))

const plans = ref([])
const modules = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load() {
  error.value = ''
  try {
    ;[plans.value, modules.value] = await Promise.all([api('/crm/plans'), api('/crm/modules')])
    prices.value = Object.fromEntries(modules.value.map((m) => [m.key, { monthly: toRupees(m.price_monthly), yearly: toRupees(m.price_yearly) }]))
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const core = computed(() => modules.value.find((m) => m.core))
const switches = computed(() => modules.value.filter((m) => !m.core))
// a module a plan does not mention is on (old plans), except add-ons like barcode_scan which are off unless switched on
const addOns = ['barcode_scan']
const isOn = (p, key) => (addOns.includes(key) ? (p.features || {})[key] === true : (p.features || {})[key] !== false)
const included = (p) => switches.value.filter((m) => isOn(p, m.key)).map((m) => m.label)
const extraFlags = (p) => Object.entries(p.features || {}).filter(([k, v]) => v && !modules.value.some((m) => m.key === k) && k !== 'multi_outlet').map(([k]) => k.replace(/_/g, ' '))

// ----- module price list
const prices = ref({})
async function savePrices() {
  busy.value = true
  try {
    for (const m of modules.value) {
      const v = prices.value[m.key]
      const mo = toPaise(v.monthly || 0), ye = toPaise(v.yearly || 0)
      if (mo !== m.price_monthly || ye !== m.price_yearly) {
        await api(`/crm/modules/${m.key}/price`, { method: 'PUT', body: { price_monthly: mo, price_yearly: ye } })
      }
    }
    toast.ok('Module prices saved')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const pricesDirty = computed(() => modules.value.some((m) => {
  const v = prices.value[m.key]
  return v && (toPaise(v.monthly || 0) !== m.price_monthly || toPaise(v.yearly || 0) !== m.price_yearly)
}))

// ----- plan form
const form = ref(null)
const extra = ref('')

function openNew() {
  form.value = { code: '', name: '', monthly: '', yearly: '', max_outlets: 1, max_users: 5, extra_monthly: '', extra_yearly: '', mods: {} }
  extra.value = ''
}
function openEdit(p) {
  form.value = {
    id: p.id, code: p.code, name: p.name, monthly: toRupees(p.price_monthly), yearly: toRupees(p.price_yearly),
    max_outlets: p.max_outlets, max_users: p.max_users,
    extra_monthly: p.extra_user_monthly ? toRupees(p.extra_user_monthly) : '', extra_yearly: p.extra_user_yearly ? toRupees(p.extra_user_yearly) : '',
    mods: Object.fromEntries(switches.value.map((m) => [m.key, isOn(p, m.key)])),
  }
  extra.value = Object.keys(p.features || {}).filter((k) => !modules.value.some((m) => m.key === k) && k !== 'multi_outlet').join(', ')
}
const suggested = computed(() => {
  if (!form.value) return { m: 0, y: 0 }
  let m = core.value?.price_monthly || 0
  let y = core.value?.price_yearly || 0
  for (const s of switches.value) if (form.value.mods[s.key]) { m += s.price_monthly; y += s.price_yearly }
  return { m, y }
})
function useSuggested() {
  form.value.monthly = toRupees(suggested.value.m)
  form.value.yearly = toRupees(suggested.value.y)
}
async function save() {
  const f = form.value
  const features = {}
  for (const s of switches.value) features[s.key] = !!f.mods[s.key]
  for (const k of extra.value.split(',').map((s) => s.trim().toLowerCase().replace(/\s+/g, '_')).filter(Boolean)) features[k] = true
  busy.value = true
  try {
    const body = {
      name: f.name, price_monthly: toPaise(f.monthly || 0), price_yearly: toPaise(f.yearly || 0),
      max_outlets: Number(f.max_outlets), max_users: Number(f.max_users),
      extra_user_monthly: toPaise(f.extra_monthly || 0), extra_user_yearly: toPaise(f.extra_yearly || 0), features,
    }
    if (f.id) await api(`/crm/plans/${f.id}`, { method: 'PUT', body })
    else await api('/crm/plans', { method: 'POST', body: { ...body, code: f.code, is_active: true } })
    toast.ok('Plan saved')
    form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function toggle(p) {
  try {
    await api(`/crm/plans/${p.id}/active`, { method: 'POST', body: { is_active: !p.is_active } })
    toast.ok(p.is_active ? 'Plan deactivated' : 'Plan activated')
    await load()
  } catch (e) { toast.error(e.message) }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Plans</h1>
      <button v-if="canWrite" class="btn" @click="openNew">+ New plan</button>
    </div>

    <p v-if="loading" class="empty">Loading</p>
    <div v-else-if="error" class="card pad stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>

    <template v-else>
      <!-- module price list -->
      <div class="card pad stack">
        <div class="row wrap">
          <h3>Module prices</h3>
          <span class="muted small">Used only to suggest a plan's price. Changing them does not change existing plans or invoices.</span>
        </div>
        <div class="mp head small muted"><span>Module</span><span>Per month (Rs)</span><span>Per year (Rs)</span></div>
        <div v-for="m in modules" :key="m.key" class="mp">
          <div>
            <div class="bold">{{ m.label }} <span v-if="m.core" class="badge">Base, always included</span></div>
            <div class="small muted">{{ m.description }}</div>
            <div v-if="m.unlocks.length" class="small faint">Unlocks: {{ m.unlocks.join(', ') }}</div>
          </div>
          <input v-if="prices[m.key]" v-model="prices[m.key].monthly" class="input" type="number" min="0" step="0.01" inputmode="decimal" :disabled="!canWrite" aria-label="Per month" />
          <input v-if="prices[m.key]" v-model="prices[m.key].yearly" class="input" type="number" min="0" step="0.01" inputmode="decimal" :disabled="!canWrite" aria-label="Per year" />
        </div>
        <div v-if="canWrite"><button class="btn" :disabled="busy || !pricesDirty" @click="savePrices">Save module prices</button></div>
      </div>

      <!-- plans -->
      <div class="card">
        <p v-if="!plans.length" class="empty">No plans yet</p>
        <div v-else class="list">
          <div v-for="p in plans" :key="p.id" class="list-row" :class="{ off: !p.is_active }">
            <div class="grow">
              <div class="title">{{ p.name }} <span class="muted small">({{ p.code }})</span> <span v-if="!p.is_active" class="badge off">Inactive</span></div>
              <div class="small muted">{{ formatINR(p.price_monthly) }} / month · {{ formatINR(p.price_yearly) }} / year (before GST)</div>
              <div class="small muted">Up to {{ p.max_outlets }} outlet(s), {{ p.max_users }} users · {{ p.brands }} restaurant(s) using it</div>
              <div class="small muted">
                <template v-if="p.extra_user_monthly || p.extra_user_yearly">Extra users: {{ formatINR(p.extra_user_monthly) }} / user / month · {{ formatINR(p.extra_user_yearly) }} / user / year</template>
                <template v-else>Extra users: not sold on this plan</template>
              </div>
              <div class="row wrap tags">
                <span class="badge solid">Billing and POS</span>
                <span v-for="f in included(p)" :key="f" class="badge">{{ f }}</span>
                <span v-for="f in extraFlags(p)" :key="f" class="badge">{{ f }}</span>
              </div>
            </div>
            <div v-if="canWrite" class="actions">
              <button class="btn btn-outline btn-sm" @click="openEdit(p)">Edit</button>
              <button class="btn btn-outline btn-sm" @click="toggle(p)">{{ p.is_active ? 'Deactivate' : 'Activate' }}</button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <Modal v-if="form" :title="form.id ? 'Edit plan' : 'New plan'" wide @close="form = null">
      <form id="planform" class="form-grid" @submit.prevent="save">
        <label class="field"><span class="label">Name</span><input v-model="form.name" class="input" maxlength="60" required autofocus placeholder="for example Billing only" /></label>
        <label class="field"><span class="label">Code</span><input v-model="form.code" class="input" maxlength="30" pattern="[a-z0-9][a-z0-9_\-]{1,29}" :disabled="!!form.id" required /><span class="hint">Lowercase, cannot change later</span></label>

        <div class="field full">
          <span class="label">Modules in this plan</span>
          <div class="modbox">
            <div class="mod on"><span class="tick"><Icon name="check" /></span><div class="grow"><div class="bold">{{ core?.label }}</div><div class="small muted">Always included</div></div><span class="small muted">{{ formatINR(core?.price_monthly || 0) }}/mo</span></div>
            <label v-for="m in switches" :key="m.key" class="mod" :class="{ on: form.mods[m.key] }">
              <input v-model="form.mods[m.key]" type="checkbox" />
              <div class="grow"><div class="bold">{{ m.label }}</div><div class="small muted">{{ m.description }}</div></div>
              <span class="small muted">{{ formatINR(m.price_monthly) }}/mo</span>
            </label>
          </div>
          <span class="hint">A module that is not ticked is hidden from every user of that restaurant and the server refuses it</span>
        </div>

        <div class="field full">
          <div class="quote">
            <span>Suggested from module prices: <b>{{ formatINR(suggested.m) }}</b> / month · <b>{{ formatINR(suggested.y) }}</b> / year</span>
            <button type="button" class="btn btn-outline btn-sm" @click="useSuggested">Use these prices</button>
          </div>
        </div>

        <label class="field"><span class="label">Price per month (Rs, before GST)</span><input v-model="form.monthly" class="input" type="number" min="0" step="0.01" inputmode="decimal" required /></label>
        <label class="field"><span class="label">Price per year (Rs, before GST)</span><input v-model="form.yearly" class="input" type="number" min="0" step="0.01" inputmode="decimal" required /></label>
        <label class="field"><span class="label">Max outlets</span><input v-model.number="form.max_outlets" class="input" type="number" min="1" max="1000" required /></label>
        <label class="field"><span class="label">Max users</span><input v-model.number="form.max_users" class="input" type="number" min="1" max="10000" required /></label>
        <label class="field"><span class="label">Extra user, per month (Rs, before GST)</span><input v-model="form.extra_monthly" class="input" type="number" min="0" step="0.01" inputmode="decimal" placeholder="0 = not sold" /></label>
        <label class="field"><span class="label">Extra user, per year (Rs, before GST)</span><input v-model="form.extra_yearly" class="input" type="number" min="0" step="0.01" inputmode="decimal" placeholder="0 = not sold" /><span class="hint">What a restaurant pays for each user above "Max users". 0 = this plan does not sell extra users.</span></label>
        <label class="field full"><span class="label">Other flags (comma separated, the POS ignores them)</span><input v-model="extra" class="input" placeholder="for example white_label, api_access" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="planform" :disabled="busy">Save plan</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.off { opacity: .65; }
.tags { margin-top: 4px; }
.mp { display: grid; grid-template-columns: 1fr 140px 140px; gap: 12px; align-items: center; }
.mp.head { padding-bottom: 2px; }
.modbox { display: grid; gap: 8px; }
.mod { display: flex; gap: 12px; align-items: center; padding: 12px; border: 1px solid var(--c-border); border-radius: 10px; cursor: pointer; }
.mod.on { border-color: var(--c-border-strong); background: var(--c-surface-alt); }
.mod input { width: 18px; height: 18px; accent-color: var(--c-primary); }
.mod .tick { width: 16px; display: inline-flex; justify-content: center; }
.quote { display: flex; gap: 12px; align-items: center; justify-content: space-between; flex-wrap: wrap; padding: 12px; border: 1px dashed var(--c-border-strong); border-radius: 10px; }
@media (max-width: 640px) { .mp { grid-template-columns: 1fr 1fr; } .mp > :first-child { grid-column: 1 / -1; } .mp.head { display: none; } }
</style>
