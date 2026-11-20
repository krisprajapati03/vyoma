<script setup>
import { ref, computed, watch, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import { todayStr, thisMonth, shiftMonth, monthLabel, dateLabel, dowLabel, STATUS, STATUS_LIST } from './common.js'

const toast = useToast()
const tab = ref('day') // day | month
const loading = ref(true)
const error = ref('')
const busy = ref(false)

// ---------- daily sheet ----------
const date = ref(todayStr())
const sheet = ref([])
async function loadDay() {
  loading.value = true; error.value = ''
  try { sheet.value = (await api(`/attendance?date=${date.value}`)).items }
  catch (e) { error.value = e.message } finally { loading.value = false }
}
const counts = computed(() => {
  const c = { present: 0, absent: 0, half_day: 0, leave: 0, none: 0 }
  for (const r of sheet.value) c[r.status || 'none']++
  return c
})
const isToday = computed(() => date.value === todayStr())
function stepDay(n) {
  const [y, m, d] = date.value.split('-').map(Number)
  const nd = new Date(y, m - 1, d + n)
  const s = `${nd.getFullYear()}-${String(nd.getMonth() + 1).padStart(2, '0')}-${String(nd.getDate()).padStart(2, '0')}`
  if (s <= todayStr()) date.value = s
}

async function mark(r, status) {
  if (r.status === status) return clear(r)
  const prev = { ...r }
  r.status = status
  try {
    await api('/attendance', { method: 'PUT', body: { employee_id: r.employee_id, date: date.value, status, check_in: r.check_in, check_out: r.check_out, note: r.note } })
  } catch (e) { Object.assign(r, prev); toast.error(e.message) }
}
async function clear(r) {
  const prev = r.status
  r.status = ''
  try { await api(`/attendance?employee_id=${r.employee_id}&date=${date.value}`, { method: 'DELETE' }) }
  catch (e) { r.status = prev; toast.error(e.message) }
}
async function markAll(status, overwrite) {
  busy.value = true
  try {
    const r = await api('/attendance/bulk', { method: 'POST', body: { date: date.value, status, overwrite } })
    toast.ok(`${r.marked} marked`); await loadDay()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const detail = ref(null)
async function saveDetail() {
  const r = detail.value
  if (!r.status) return toast.error('Choose a status first')
  busy.value = true
  try {
    await api('/attendance', { method: 'PUT', body: { employee_id: r.employee_id, date: date.value, status: r.status, check_in: r.check_in, check_out: r.check_out, note: r.note } })
    detail.value = null; await loadDay()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// ---------- monthly grid ----------
const month = ref(thisMonth())
const grid = ref({ days_in_month: 0, employees: [] })
async function loadMonth() {
  loading.value = true; error.value = ''
  try { grid.value = await api(`/attendance/month?month=${month.value}`) }
  catch (e) { error.value = e.message } finally { loading.value = false }
}
const dayNums = computed(() => Array.from({ length: grid.value.days_in_month }, (_, i) => i + 1))
const canNext = computed(() => month.value < thisMonth())
const isFuture = (d) => `${month.value}-${String(d).padStart(2, '0')}` > todayStr()
function openDay(d) { if (isFuture(d)) return; date.value = `${month.value}-${String(d).padStart(2, '0')}`; tab.value = 'day' }

watch(tab, () => (tab.value === 'day' ? loadDay() : loadMonth()))
watch(date, loadDay)
watch(month, loadMonth)
onMounted(loadDay)
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Attendance</h1></div>
    <div class="row tabs">
      <button class="chip" :class="{ on: tab === 'day' }" @click="tab = 'day'">Daily sheet</button>
      <button class="chip" :class="{ on: tab === 'month' }" @click="tab = 'month'">Monthly grid</button>
    </div>

    <p v-if="error" class="card pad error-text">{{ error }} <button class="btn btn-outline btn-sm" @click="tab === 'day' ? loadDay() : loadMonth()">Retry</button></p>

    <!-- daily -->
    <template v-if="tab === 'day'">
      <div class="card pad row datebar">
        <button class="btn btn-outline" aria-label="Previous day" @click="stepDay(-1)">‹</button>
        <div class="grow center">
          <input class="input" type="date" v-model="date" :max="todayStr()" />
          <div class="muted small">{{ dowLabel(date) }}{{ isToday ? ' · Today' : '' }}</div>
        </div>
        <button class="btn btn-outline" aria-label="Next day" :disabled="isToday" @click="stepDay(1)">›</button>
      </div>

      <div class="card pad stack" v-if="sheet.length">
        <div class="row wrap chips">
          <button class="btn" :disabled="busy" @click="markAll('present', false)">Mark everyone unmarked as present</button>
          <button class="btn btn-outline" :disabled="busy" @click="markAll('present', true)">All present</button>
        </div>
        <div class="muted small">Present {{ counts.present }} · Half day {{ counts.half_day }} · Leave {{ counts.leave }} · Absent {{ counts.absent }} · Not marked {{ counts.none }}</div>
      </div>

      <p v-if="loading" class="empty">Loading...</p>
      <div v-else-if="!sheet.length" class="card empty">No employees yet. Add them in the Employees screen first.</div>
      <div v-else class="card list">
        <div v-for="r in sheet" :key="r.employee_id" class="list-row arow">
          <div class="grow">
            <div class="title">{{ r.name }}</div>
            <div class="muted small">{{ r.designation || '—' }}<span v-if="r.check_in || r.check_out"> · {{ r.check_in || '--:--' }} to {{ r.check_out || '--:--' }}</span></div>
          </div>
          <div class="seg" role="group" :aria-label="`Attendance of ${r.name}`">
            <button v-for="s in STATUS_LIST" :key="s.v" class="segbtn" :class="{ on: r.status === s.v }" :title="s.text" :aria-pressed="r.status === s.v" @click="mark(r, s.v)">
              <b>{{ s.short }}</b><span class="lbl">{{ s.text }}</span>
            </button>
          </div>
          <button class="btn btn-ghost btn-sm" aria-label="Times and note" @click="detail = { ...r }">⋯</button>
        </div>
      </div>
      <p class="muted small">P = Present, A = Absent, H = Half day, L = Leave. Tap the same button again to clear. Future dates cannot be marked.</p>
    </template>

    <!-- monthly -->
    <template v-else>
      <div class="card pad row datebar">
        <button class="btn btn-outline" aria-label="Previous month" @click="month = shiftMonth(month, -1)">‹</button>
        <div class="grow center bold">{{ monthLabel(month) }}</div>
        <button class="btn btn-outline" aria-label="Next month" :disabled="!canNext" @click="month = shiftMonth(month, 1)">›</button>
      </div>
      <p v-if="loading" class="empty">Loading...</p>
      <div v-else-if="!grid.employees.length" class="card empty">No employees yet.</div>
      <div v-else class="card gridwrap">
        <table class="grid">
          <thead>
            <tr>
              <th class="sticky">Employee</th>
              <th v-for="d in dayNums" :key="d" class="dcol" :class="{ fut: isFuture(d) }"><button class="dbtn" :disabled="isFuture(d)" @click="openDay(d)">{{ d }}</button></th>
              <th>P</th><th>H</th><th>L</th><th>A</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="e in grid.employees" :key="e.employee_id">
              <td class="sticky name">{{ e.name }}</td>
              <td v-for="(s, i) in e.days" :key="i" class="cell" :class="s">{{ s ? STATUS[s].short : '' }}</td>
              <td class="num">{{ e.present }}</td><td class="num">{{ e.half_day }}</td><td class="num">{{ e.leave }}</td><td class="num">{{ e.absent }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="muted small">P = Present, H = Half day, L = Leave, A = Absent. Tap a day number to open that day's sheet.</p>
    </template>

    <Modal v-if="detail" :title="`${detail.name} · ${dateLabel(date)}`" @close="detail = null">
      <form class="stack" id="attform" @submit.prevent="saveDetail">
        <div class="field"><span class="label">Status</span>
          <div class="row wrap chips">
            <button v-for="s in STATUS_LIST" :key="s.v" type="button" class="chip" :class="{ on: detail.status === s.v }" @click="detail.status = s.v">{{ s.text }}</button>
          </div>
        </div>
        <div class="form-grid">
          <label class="field"><span class="label">Check-in</span><input class="input" type="time" v-model="detail.check_in" /></label>
          <label class="field"><span class="label">Check-out</span><input class="input" type="time" v-model="detail.check_out" /></label>
          <label class="field full"><span class="label">Note</span><input class="input" v-model="detail.note" maxlength="300" placeholder="Optional" /></label>
        </div>
      </form>
      <template #footer><button class="btn btn-outline" @click="detail = null">Cancel</button><button class="btn" form="attform" :disabled="busy">Save</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.center { text-align: center; }
.wrap { flex-wrap: wrap; }
.chips { gap: 8px; }
.tabs { gap: 8px; }
.chip { min-height: 40px; padding: 6px 14px; border-radius: 999px; border: 1px solid var(--c-border-strong); background: var(--c-surface); cursor: pointer; font-weight: 600; }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.datebar { gap: 10px; }
.seg { display: flex; gap: 6px; flex-shrink: 0; }
.segbtn { min-width: 44px; min-height: 44px; padding: 4px 8px; border-radius: 10px; border: 1px solid var(--c-border-strong); background: var(--c-surface); cursor: pointer; display: flex; flex-direction: column; align-items: center; justify-content: center; line-height: 1.1; }
.segbtn b { font-size: 16px; }
.segbtn .lbl { display: none; font-size: 11px; }
.segbtn.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
@media (min-width: 900px) { .segbtn { min-width: 76px; } .segbtn .lbl { display: block; } }
/* phone: name + P A H L + more, all on one line */
@media (max-width: 560px) { .seg { gap: 4px; } .segbtn { min-width: 34px; min-height: 34px; padding: 2px 4px; border-radius: 8px; } .segbtn b { font-size: 14px; } }

.gridwrap { overflow-x: auto; }
.grid { border-collapse: collapse; font-size: 12px; min-width: 100%; }
.grid th, .grid td { border-bottom: 1px solid var(--c-border); padding: 4px 3px; text-align: center; white-space: nowrap; }
.grid th { background: var(--c-surface-alt); position: relative; }
.sticky { position: sticky; left: 0; background: var(--c-surface); text-align: left !important; padding-left: 10px !important; padding-right: 10px !important; z-index: 1; border-right: 1px solid var(--c-border); }
th.sticky { background: var(--c-surface-alt); }
.name { font-weight: 600; max-width: 130px; overflow: hidden; text-overflow: ellipsis; }
.dcol { min-width: 26px; }
.dbtn { border: 0; background: transparent; cursor: pointer; font-weight: 700; padding: 6px 2px; min-width: 26px; }
.dbtn:disabled { cursor: default; color: var(--c-text-faint); }
.cell { font-weight: 800; }
.cell.absent { background: var(--c-secondary); }
.cell.half_day, .cell.leave { border: 1px dashed var(--c-border-strong); }
.num { font-weight: 700; padding: 4px 8px !important; }
</style>
