<script setup>
/**
 * Customers and loyalty points: the points rules (owner), the customer book, and each customer's points history.
 * The cashier adds a customer by mobile number while billing (POS > Bill & pay). Points are earned on every paid bill.
 */
import { ref, computed, watch, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import Modal from '@shared/ui/Modal.vue'

const auth = useAuth()
const toast = useToast()
const canSettings = computed(() => auth.can('settings.manage'))
const canAdjust = computed(() => ['owner', 'manager'].includes(auth.me?.role))

const rules = ref(null)
const rulesBusy = ref(false)
const data = ref({ customers: [], total: 0, points_outstanding: 0 })
const loading = ref(true)
const q = ref('')
const open = ref(null)          // { customer, ledger }
const adjust = ref({ points: '', note: '' })
const adjBusy = ref(false)

async function loadRules() {
  try {
    const s = await api('/loyalty/settings')
    rules.value = { ...s, value_rupees: toRupees(s.point_value), max_percent: s.max_redeem_bp / 100 }
  } catch (e) { toast.error(e.message) }
}
async function load() {
  loading.value = true
  try { data.value = await api('/customers?q=' + encodeURIComponent(q.value.trim())) }
  catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(() => { loadRules(); load() })
let t
watch(q, () => { clearTimeout(t); t = setTimeout(load, 300) })

async function saveRules() {
  const r = rules.value
  rulesBusy.value = true
  try {
    await api('/loyalty/settings', {
      method: 'PUT',
      body: {
        enabled: r.enabled, earn_per_100: Math.round(Number(r.earn_per_100) || 0), point_value: toPaise(r.value_rupees),
        min_redeem: Math.round(Number(r.min_redeem) || 0), max_redeem_bp: Math.round(Number(r.max_percent) * 100),
      },
    })
    toast.ok('Points rules saved')
    await loadRules()
  } catch (e) { toast.error(e.message) } finally { rulesBusy.value = false }
}

const example = computed(() => {
  const r = rules.value
  if (!r) return ''
  const earned = Math.floor((100000 * (Number(r.earn_per_100) || 0)) / 10000)
  return `A ₹1,000 bill earns ${earned} points. ${Math.round(Number(r.min_redeem) || 0) || 1} points are worth ${formatINR((Math.max(Number(r.min_redeem) || 0, 1)) * toPaise(r.value_rupees || 0))}.`
})

async function show(c) {
  adjust.value = { points: '', note: '' }
  try { open.value = await api(`/customers/${c.id}/ledger`) } catch (e) { toast.error(e.message) }
}
async function saveAdjust() {
  adjBusy.value = true
  try {
    await api(`/customers/${open.value.customer.id}/adjust`, { method: 'POST', body: { points: Math.round(Number(adjust.value.points)), note: adjust.value.note } })
    toast.ok('Points updated')
    await show(open.value.customer)
    load()
  } catch (e) { toast.error(e.message) } finally { adjBusy.value = false }
}

const date = (iso) => (iso ? new Date(iso).toLocaleDateString('en-IN', { day: '2-digit', month: 'short', year: 'numeric' }) : 'Never')
const kind = { earn: 'Earned', redeem: 'Used', adjust: 'Correction' }
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Customers &amp; loyalty</h1></div>

    <form v-if="canSettings && rules" class="card pad stack" @submit.prevent="saveRules">
      <h2>Points rules</h2>
      <label class="row sw"><span class="switch"><input type="checkbox" v-model="rules.enabled" /><span /></span>
        <span><b>Give loyalty points</b><br /><span class="small muted">When on, customers earn points on every paid bill and can use them as a discount.</span></span>
      </label>
      <div class="form-grid" :class="{ dim: !rules.enabled }">
        <label class="field"><span class="label">Points earned per ₹100 paid</span>
          <input class="input" type="number" min="0" max="1000" inputmode="numeric" v-model="rules.earn_per_100" required />
        </label>
        <label class="field"><span class="label">One point is worth (₹)</span>
          <input class="input" type="number" min="0.01" max="1000" step="0.01" inputmode="decimal" v-model="rules.value_rupees" required />
        </label>
        <label class="field"><span class="label">Least points to use at once</span>
          <input class="input" type="number" min="0" inputmode="numeric" v-model="rules.min_redeem" required />
        </label>
        <label class="field"><span class="label">Points can pay at most (% of bill)</span>
          <input class="input" type="number" min="0" max="100" step="1" inputmode="numeric" v-model="rules.max_percent" required />
        </label>
      </div>
      <p class="hint">{{ example }}</p>
      <div class="row" style="justify-content:flex-end"><button class="btn" :disabled="rulesBusy">Save rules</button></div>
    </form>

    <div class="stats">
      <div class="card pad"><div class="small muted">Customers</div><div class="big">{{ data.total }}</div></div>
      <div class="card pad"><div class="small muted">Points outstanding</div><div class="big">{{ data.points_outstanding }}</div></div>
    </div>

    <input class="input search" v-model="q" placeholder="Search by name or mobile number..." />

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <p v-else-if="!data.customers.length" class="empty">{{ q ? 'No customer matches.' : 'No customers yet. The cashier adds them while billing.' }}</p>
      <div v-else class="list">
        <button v-for="c in data.customers" :key="c.id" class="list-row rowbtn" @click="show(c)">
          <div class="grow">
            <div class="title">{{ c.name || 'No name' }}</div>
            <div class="small muted">{{ c.phone }} · {{ c.visits }} visit{{ c.visits === 1 ? '' : 's' }} · {{ formatINR(c.total_spent) }} spent · last {{ date(c.last_visit_at) }}</div>
          </div>
          <span class="badge solid">{{ c.points }} pts</span>
        </button>
      </div>
    </div>

    <Modal v-if="open" :title="open.customer.name || open.customer.phone" @close="open = null">
      <div class="stack">
        <div class="row wrap"><span class="badge solid">{{ open.customer.points }} points</span>
          <span class="muted small">{{ open.customer.phone }} · {{ open.customer.visits }} visits · {{ formatINR(open.customer.total_spent) }} spent</span></div>

        <form v-if="canAdjust" class="stack adj" @submit.prevent="saveAdjust">
          <h3>Correct points</h3>
          <div class="row wrap">
            <input class="input pts" type="number" inputmode="numeric" v-model="adjust.points" placeholder="+50 or -20" required aria-label="Points to add or remove" />
            <input class="input grow" v-model="adjust.note" maxlength="120" placeholder="Reason (required)" required aria-label="Reason" />
            <button class="btn btn-outline" :disabled="adjBusy">Save</button>
          </div>
        </form>

        <h3>History</h3>
        <p v-if="!open.ledger.length" class="muted small">No points moved yet.</p>
        <div v-else class="hist">
          <div v-for="(l, i) in open.ledger" :key="i" class="hrow">
            <div class="grow"><b>{{ kind[l.kind] }}</b> <span class="muted small">{{ l.invoice_no || l.note }}</span><div class="small muted">{{ new Date(l.at).toLocaleString('en-IN', { dateStyle: 'medium', timeStyle: 'short' }) }}</div></div>
            <div class="bold">{{ l.points > 0 ? '+' : '' }}{{ l.points }}</div>
            <div class="small muted bal">bal {{ l.balance_after }}</div>
          </div>
        </div>
      </div>
    </Modal>
  </div>
</template>

<style scoped>
.stats { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.big { font-size: 24px; font-weight: 800; }
.search { max-width: 380px; }
.dim { opacity: .5; }
.rowbtn { width: 100%; text-align: left; background: none; border: 0; border-bottom: 1px solid var(--c-border); cursor: pointer; }
.pts { width: 120px; }
.adj { border: 1px solid var(--c-border); border-radius: 12px; padding: 12px; }
.hist { display: flex; flex-direction: column; max-height: 320px; overflow: auto; }
.hrow { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-bottom: 1px solid var(--c-border); }
.bal { min-width: 64px; text-align: right; }
</style>
