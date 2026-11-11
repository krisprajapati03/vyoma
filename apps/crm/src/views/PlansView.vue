<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'

const auth = useAuth()
const toast = useToast()
const canWrite = computed(() => auth.can('plans.write'))

const plans = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load() {
  error.value = ''
  try { plans.value = await api('/crm/plans') } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

// features are free flags; the common ones are offered as checkboxes
const KNOWN = [['qr_ordering', 'QR ordering'], ['inventory', 'Inventory'], ['multi_outlet', 'Multi outlet'], ['hr', 'HR and payroll'], ['reports', 'Advanced reports']]
const form = ref(null)
const extra = ref('')

function openNew() {
  form.value = { code: '', name: '', monthly: '', yearly: '', max_outlets: 1, max_users: 5, features: {}, is_active: true }
  extra.value = ''
}
function openEdit(p) {
  form.value = { id: p.id, code: p.code, name: p.name, monthly: toRupees(p.price_monthly), yearly: toRupees(p.price_yearly), max_outlets: p.max_outlets, max_users: p.max_users, features: { ...(p.features || {}) } }
  extra.value = Object.keys(p.features || {}).filter((k) => !KNOWN.some((x) => x[0] === k)).join(', ')
}
async function save() {
  const f = form.value
  const features = {}
  for (const [k] of KNOWN) features[k] = !!f.features[k]
  for (const k of extra.value.split(',').map((s) => s.trim().toLowerCase().replace(/\s+/g, '_')).filter(Boolean)) features[k] = true
  busy.value = true
  try {
    const body = { name: f.name, price_monthly: toPaise(f.monthly || 0), price_yearly: toPaise(f.yearly || 0), max_outlets: Number(f.max_outlets), max_users: Number(f.max_users), features }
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
const featureList = (p) => Object.entries(p.features || {}).filter(([, v]) => v).map(([k]) => k.replace(/_/g, ' '))
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Plans</h1>
      <button v-if="canWrite" class="btn" @click="openNew">+ New plan</button>
    </div>

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!plans.length" class="empty">No plans yet.</p>
      <div v-else class="list">
        <div v-for="p in plans" :key="p.id" class="list-row" :class="{ off: !p.is_active }">
          <div class="grow">
            <div class="title">{{ p.name }} <span class="muted small">({{ p.code }})</span> <span v-if="!p.is_active" class="badge off">Inactive</span></div>
            <div class="small muted">{{ formatINR(p.price_monthly) }} / month · {{ formatINR(p.price_yearly) }} / year (before GST)</div>
            <div class="small muted">Up to {{ p.max_outlets }} outlet(s), {{ p.max_users }} users · {{ p.brands }} restaurant(s) using it</div>
            <div class="row wrap tags"><span v-for="f in featureList(p)" :key="f" class="badge">{{ f }}</span></div>
          </div>
          <div v-if="canWrite" class="actions">
            <button class="btn btn-outline btn-sm" @click="openEdit(p)">Edit</button>
            <button class="btn btn-outline btn-sm" @click="toggle(p)">{{ p.is_active ? 'Deactivate' : 'Activate' }}</button>
          </div>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit plan' : 'New plan'" wide @close="form = null">
      <form id="planform" class="form-grid" @submit.prevent="save">
        <label class="field"><span class="label">Name</span><input v-model="form.name" class="input" maxlength="60" required autofocus /></label>
        <label class="field"><span class="label">Code</span><input v-model="form.code" class="input" maxlength="30" pattern="[a-z0-9][a-z0-9_\-]{1,29}" :disabled="!!form.id" required /><span class="hint">Lowercase, cannot change later.</span></label>
        <label class="field"><span class="label">Price per month (Rs, before GST)</span><input v-model="form.monthly" class="input" type="number" min="0" step="0.01" inputmode="decimal" required /></label>
        <label class="field"><span class="label">Price per year (Rs, before GST)</span><input v-model="form.yearly" class="input" type="number" min="0" step="0.01" inputmode="decimal" required /></label>
        <label class="field"><span class="label">Max outlets</span><input v-model.number="form.max_outlets" class="input" type="number" min="1" max="1000" required /></label>
        <label class="field"><span class="label">Max users</span><input v-model.number="form.max_users" class="input" type="number" min="1" max="10000" required /></label>
        <div class="field full"><span class="label">Features</span>
          <div class="row wrap"><label v-for="k in KNOWN" :key="k[0]" class="check"><input v-model="form.features[k[0]]" type="checkbox" />{{ k[1] }}</label></div>
        </div>
        <label class="field full"><span class="label">Other feature flags (comma separated)</span><input v-model="extra" class="input" placeholder="for example white_label, api_access" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="planform" :disabled="busy">Save plan</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.off { opacity: .65; }
.tags { margin-top: 4px; }
</style>
