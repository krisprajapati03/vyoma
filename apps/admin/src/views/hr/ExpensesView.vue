<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { todayStr, ymd, dateLabel, EXPENSE_MODES } from './common.js'

const toast = useToast()
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const cats = ref([])
const list = ref({ items: [], total: 0 })
const summary = ref({ by_category: [], by_day: [], by_month: [], total: 0 })

const preset = ref('month')
const from = ref('')
const to = ref('')
const catFilter = ref('')
const view = ref('entries') // entries | summary

function applyPreset(p) {
  preset.value = p
  const n = new Date()
  if (p === 'today') { from.value = to.value = ymd(n) }
  else if (p === 'week') { const s = new Date(n); s.setDate(n.getDate() - 6); from.value = ymd(s); to.value = ymd(n) }
  else if (p === 'month') { from.value = ymd(new Date(n.getFullYear(), n.getMonth(), 1)); to.value = ymd(n) }
  else if (p === 'last') { from.value = ymd(new Date(n.getFullYear(), n.getMonth() - 1, 1)); to.value = ymd(new Date(n.getFullYear(), n.getMonth(), 0)) }
  if (p !== 'custom') load()
}

async function load() {
  loading.value = true; error.value = ''
  try {
    const q = `from=${from.value}&to=${to.value}`
    const [c, l, s] = await Promise.all([
      api('/expense-categories'),
      api(`/expenses?${q}${catFilter.value ? `&category_id=${catFilter.value}` : ''}`),
      api(`/expenses/summary?${q}`),
    ])
    cats.value = c; list.value = l; summary.value = s
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(() => applyPreset('month'))

const activeCats = computed(() => cats.value.filter((c) => c.is_active))
const maxCat = computed(() => Math.max(1, ...summary.value.by_category.map((b) => b.total)))
const maxDay = computed(() => Math.max(1, ...summary.value.by_day.map((b) => b.total)))

// group the entries by day for the list
const grouped = computed(() => {
  const g = []
  for (const e of list.value.items) {
    let last = g[g.length - 1]
    if (!last || last.date !== e.expense_date) { last = { date: e.expense_date, total: 0, rows: [] }; g.push(last) }
    last.rows.push(e); last.total += e.amount
  }
  return g
})

// ---- add / edit ----
const form = ref(null)
const removing = ref(null)
function openAdd() {
  const last = cats.value.find((c) => c.id === localStorage.getItem('exp_last_cat') && c.is_active)
  form.value = { id: '', category_id: last?.id || activeCats.value[0]?.id || '', expense_date: todayStr(), amount: '', paid_via: 'cash', note: '' }
}
function openEdit(e) {
  form.value = { id: e.id, category_id: e.category_id, expense_date: e.expense_date, amount: toRupees(e.amount), paid_via: e.paid_via || '', note: e.note }
}
async function save(again) {
  const f = form.value
  const amount = toPaise(f.amount)
  if (!f.category_id) return toast.error('Choose a category')
  if (!(amount > 0)) return toast.error('Enter an amount')
  busy.value = true
  try {
    const body = { category_id: f.category_id, expense_date: f.expense_date, amount, paid_via: f.paid_via, note: f.note }
    await api(f.id ? `/expenses/${f.id}` : '/expenses', { method: f.id ? 'PUT' : 'POST', body })
    try { localStorage.setItem('exp_last_cat', f.category_id) } catch { /* ignore */ }
    toast.ok('Expense saved')
    if (again) form.value = { ...f, id: '', amount: '', note: '' }
    else form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function confirmRemove() {
  busy.value = true
  try { await api(`/expenses/${removing.value.id}`, { method: 'DELETE' }); toast.ok('Expense deleted'); removing.value = null; await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// ---- categories ----
const catsOpen = ref(false)
const newCat = ref('')
const editCat = ref(null)
async function catRun(fn) {
  busy.value = true
  try { await fn(); await load(); return true } catch (e) { toast.error(e.message); return false } finally { busy.value = false }
}
const addCat = async () => { if (await catRun(() => api('/expense-categories', { method: 'POST', body: { name: newCat.value } }))) newCat.value = '' }
const saveCat = async () => { if (await catRun(() => api(`/expense-categories/${editCat.value.id}`, { method: 'PUT', body: { name: editCat.value.name, is_active: editCat.value.is_active } }))) editCat.value = null }
const delCat = (c) => catRun(() => api(`/expense-categories/${c.id}`, { method: 'DELETE' }))
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Expenses</h1>
      <button class="btn btn-outline" @click="catsOpen = true">Categories</button>
      <button class="btn" :disabled="!cats.length" @click="openAdd">+ Add expense</button>
    </div>

    <div class="card pad stack">
      <div class="row wrap chips">
        <button v-for="p in [['today', 'Today'], ['week', 'Last 7 days'], ['month', 'This month'], ['last', 'Last month'], ['custom', 'Custom']]" :key="p[0]"
          class="chip" :class="{ on: preset === p[0] }" @click="applyPreset(p[0])">{{ p[1] }}</button>
      </div>
      <div class="form-grid">
        <label class="field"><span class="label">From</span><input class="input" type="date" v-model="from" :max="todayStr()" @change="preset = 'custom'; load()" /></label>
        <label class="field"><span class="label">To</span><input class="input" type="date" v-model="to" :max="todayStr()" @change="preset = 'custom'; load()" /></label>
        <label class="field full"><span class="label">Category</span>
          <select class="input" v-model="catFilter" @change="load"><option value="">All categories</option><option v-for="c in cats" :key="c.id" :value="c.id">{{ c.name }}</option></select>
        </label>
      </div>
    </div>

    <p v-if="error" class="card pad error-text">{{ error }} <button class="btn btn-outline btn-sm" @click="load">Retry</button></p>
    <p v-else-if="loading" class="empty">Loading...</p>
    <template v-else>
      <div class="card pad total">
        <div class="muted small">Total spent</div>
        <div class="big">{{ formatINR(list.total) }}</div>
        <div class="muted small">{{ list.items.length }} entries · {{ dateLabel(from) }} to {{ dateLabel(to) }}</div>
      </div>

      <div class="row tabs">
        <button class="chip" :class="{ on: view === 'entries' }" @click="view = 'entries'">Entries</button>
        <button class="chip" :class="{ on: view === 'summary' }" @click="view = 'summary'">Totals</button>
      </div>

      <template v-if="view === 'entries'">
        <div v-if="!list.items.length" class="card empty">No expenses in this period. Tap "+ Add expense" to record one.</div>
        <section v-for="g in grouped" :key="g.date" class="stack">
          <div class="row"><h3>{{ dateLabel(g.date) }}</h3><span class="spacer" /><span class="bold">{{ formatINR(g.total) }}</span></div>
          <div class="card list">
            <div v-for="e in g.rows" :key="e.id" class="list-row">
              <div class="grow">
                <div class="title">{{ e.category_name }}</div>
                <div class="muted small">{{ e.note || 'No note' }}<span v-if="e.paid_via"> · {{ e.paid_via.toUpperCase() }}</span></div>
              </div>
              <div class="bold">{{ formatINR(e.amount) }}</div>
              <div class="actions">
                <button class="btn btn-outline btn-sm" @click="openEdit(e)">Edit</button>
                <button class="btn btn-ghost btn-sm" aria-label="Delete" @click="removing = e">Delete</button>
              </div>
            </div>
          </div>
        </section>
      </template>

      <template v-else>
        <div v-if="!summary.by_category.length" class="card empty">Nothing to total yet.</div>
        <div v-else class="stack">
          <div class="card pad stack">
            <h3>By category</h3>
            <div v-for="b in summary.by_category" :key="b.key" class="bar-row">
              <div class="row"><span class="grow">{{ b.name }} <span class="muted small">({{ b.count }})</span></span><span class="bold">{{ formatINR(b.total) }}</span></div>
              <div class="bar"><i :style="{ width: (b.total / maxCat * 100) + '%' }" /></div>
            </div>
          </div>
          <div class="card pad stack">
            <h3>By month</h3>
            <div v-for="b in summary.by_month" :key="b.key" class="row"><span class="grow">{{ b.name }}</span><span class="bold">{{ formatINR(b.total) }}</span></div>
          </div>
          <div class="card pad stack">
            <h3>By day</h3>
            <div v-for="b in summary.by_day" :key="b.key" class="bar-row">
              <div class="row"><span class="grow">{{ b.name }}</span><span class="bold">{{ formatINR(b.total) }}</span></div>
              <div class="bar"><i :style="{ width: (b.total / maxDay * 100) + '%' }" /></div>
            </div>
          </div>
        </div>
      </template>
    </template>

    <Modal v-if="form" :title="form.id ? 'Edit expense' : 'Add expense'" @close="form = null">
      <form class="stack" id="expform" @submit.prevent="save(false)">
        <label class="field"><span class="label">Amount (₹)</span>
          <input class="input amount" type="number" inputmode="decimal" step="0.01" min="0.01" v-model="form.amount" required autofocus placeholder="0" />
        </label>
        <div class="field"><span class="label">Category</span>
          <div class="row wrap chips">
            <button v-for="c in activeCats" :key="c.id" type="button" class="chip" :class="{ on: form.category_id === c.id }" @click="form.category_id = c.id">{{ c.name }}</button>
          </div>
        </div>
        <div class="field"><span class="label">Paid via</span>
          <div class="row wrap chips">
            <button v-for="m in EXPENSE_MODES" :key="m.v" type="button" class="chip" :class="{ on: form.paid_via === m.v }" @click="form.paid_via = m.v">{{ m.t }}</button>
          </div>
        </div>
        <div class="form-grid">
          <label class="field"><span class="label">Date</span><input class="input" type="date" v-model="form.expense_date" :max="todayStr()" required /></label>
          <label class="field"><span class="label">Note</span><input class="input" v-model="form.note" maxlength="500" placeholder="Optional" /></label>
        </div>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button v-if="!form.id" class="btn btn-secondary" :disabled="busy" @click="save(true)">Save and add another</button>
        <button class="btn" form="expform" :disabled="busy">Save</button>
      </template>
    </Modal>

    <Modal v-if="catsOpen" title="Expense categories" @close="catsOpen = false">
      <div class="stack">
        <form class="row" @submit.prevent="addCat">
          <input class="input" v-model="newCat" maxlength="60" placeholder="New category, e.g. Packaging" required />
          <button class="btn" :disabled="busy">Add</button>
        </form>
        <div class="card list">
          <div v-for="c in cats" :key="c.id" class="list-row">
            <div class="grow">
              <div class="title">{{ c.name }}</div>
              <div class="muted small">{{ c.used }} entries</div>
            </div>
            <span v-if="!c.is_active" class="badge off">Off</span>
            <div class="actions">
              <button class="btn btn-outline btn-sm" @click="editCat = { ...c }">Edit</button>
              <button v-if="!c.used" class="btn btn-ghost btn-sm" :disabled="busy" @click="delCat(c)">Delete</button>
            </div>
          </div>
        </div>
      </div>
    </Modal>

    <Modal v-if="editCat" title="Edit category" @close="editCat = null">
      <form class="stack" id="catform" @submit.prevent="saveCat">
        <label class="field"><span class="label">Name</span><input class="input" v-model="editCat.name" maxlength="60" required /></label>
        <label class="check"><input type="checkbox" v-model="editCat.is_active" /> Show in the expense form</label>
      </form>
      <template #footer><button class="btn btn-outline" @click="editCat = null">Cancel</button><button class="btn" form="catform" :disabled="busy">Save</button></template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete expense"
      :message="`Delete ${formatINR(removing.amount)} for ${removing.category_name} on ${dateLabel(removing.expense_date)}?`"
      confirm-text="Delete" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
.wrap { flex-wrap: wrap; }
.chips { gap: 8px; }
.chip { min-height: 40px; padding: 6px 14px; border-radius: 999px; border: 1px solid var(--c-border-strong); background: var(--c-surface); cursor: pointer; font-weight: 600; }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.tabs { gap: 8px; }
.total .big { font-size: 28px; font-weight: 800; }
.amount { font-size: 24px; font-weight: 700; min-height: 52px; }
.bar-row { display: flex; flex-direction: column; gap: 4px; }
.bar { height: 8px; border-radius: 999px; background: var(--c-secondary); overflow: hidden; }
.bar i { display: block; height: 100%; background: var(--c-primary); }
.grow { flex: 1; min-width: 0; }
@media (max-width: 520px) { .list-row { flex-wrap: wrap; } .list-row .actions { width: 100%; } }
</style>
