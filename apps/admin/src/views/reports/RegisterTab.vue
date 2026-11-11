<script setup>
// "Daily bills": day by day, how much came in CASH and how much ONLINE, and exactly which bills they were.
// Filter: All / Cash / Online. Tap a day to see only that day.
import { ref, computed, watch } from 'vue'
import ReportPanel from './ReportPanel.vue'
import StatTiles from './StatTiles.vue'
import { money, num, fmtDayLong, fmtDay, methodLabel } from './reportUtil'

const props = defineProps({ from: String, to: String })

const mode = ref('all')       // all | cash | online
const day = ref(null)         // a single day picked from the table, or null
watch(() => [props.from, props.to], () => { day.value = null })

const modes = [
  { key: 'all', label: 'All bills' },
  { key: 'cash', label: 'Cash' },
  { key: 'online', label: 'Online (UPI, card)' },
]
const modeName = { all: 'all bills', cash: 'cash', online: 'online' }

const tiles = (d) => [
  { label: 'Total sales', value: money(d.totals.total), sub: `${num(d.totals.bills)} bills` },
  { label: 'Cash', value: money(d.totals.cash), sub: share(d.totals.cash, d.totals.total) },
  { label: 'Online', value: money(d.totals.online), sub: share(d.totals.online, d.totals.total) },
]
const share = (part, total) => (total ? `${Math.round((part / total) * 100)}% of sales` : '')

// bills grouped by day (the server sends them in time order)
function groups(d) {
  const out = []
  for (const b of d.bills) {
    if (day.value && b.date !== day.value) continue
    let g = out[out.length - 1]
    if (!g || g.date !== b.date) { g = { date: b.date, bills: [], amount: 0 }; out.push(g) }
    g.bills.push(b)
    g.amount += b.shown
  }
  return out
}
const shownCount = (d) => groups(d).reduce((n, g) => n + g.bills.length, 0)
const time = (iso) => new Date(iso).toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Kolkata' })
const pick = (date) => { day.value = day.value === date ? null : date }
</script>

<template>
  <div class="stack">
    <div class="chips">
      <button v-for="m in modes" :key="m.key" class="chip" :class="{ on: mode === m.key }" @click="mode = m.key">{{ m.label }}</button>
    </div>

    <ReportPanel path="/reports/register" :from="from" :to="to" :extra="{ mode }" :is-empty="(d) => d.totals.bills === 0">
      <template #default="{ data }">
        <StatTiles :tiles="tiles(data)" />

        <!-- day by day -->
        <div class="card">
          <div class="list-head small">Day by day <span class="muted">(tap a day to see only its bills)</span></div>
          <div class="colhead small bold">
            <span class="grow">Date</span><span class="cell">Cash</span><span class="cell">Online</span><span class="cell">Total</span>
          </div>
          <div class="list">
            <button v-for="r in data.days" :key="r.date" class="list-row dayrow" :class="{ on: day === r.date }" @click="pick(r.date)">
              <span class="grow title">{{ fmtDayLong(r.date) }}<span class="muted small"> · {{ num(r.bills) }} bills</span></span>
              <span class="cell"><span class="lbl">Cash</span>{{ money(r.cash) }}</span>
              <span class="cell"><span class="lbl">Online</span>{{ money(r.online) }}</span>
              <span class="cell bold"><span class="lbl">Total</span>{{ money(r.total) }}</span>
            </button>
            <div class="list-row dayrow foot">
              <span class="grow title">All days</span>
              <span class="cell"><span class="lbl">Cash</span>{{ money(data.totals.cash) }}</span>
              <span class="cell"><span class="lbl">Online</span>{{ money(data.totals.online) }}</span>
              <span class="cell bold"><span class="lbl">Total</span>{{ money(data.totals.total) }}</span>
            </div>
          </div>
        </div>

        <!-- the bills -->
        <div class="row wrap">
          <h3 class="grow">
            {{ mode === 'all' ? 'Bills' : 'Bills paid with ' + modeName[mode] }}
            <span class="muted small">· {{ num(shownCount(data)) }} bills<template v-if="mode !== 'all' && !day"> · {{ money(data.matched.amount) }}</template></span>
          </h3>
          <button v-if="day" class="btn btn-outline btn-sm" @click="day = null">{{ fmtDay(day) }} ✕ show all days</button>
        </div>
        <p v-if="mode !== 'all'" class="hint">
          A bill paid part in cash and part online shows in both lists, each time with its own part of the money.
        </p>
        <div v-if="!shownCount(data)" class="card empty">No bills for this selection.</div>

        <div v-for="g in groups(data)" :key="g.date" class="card">
          <div class="list-head dayhead">
            <span class="bold">{{ fmtDayLong(g.date) }}</span>
            <span class="muted small">{{ g.bills.length }} bills</span>
            <span class="spacer" />
            <span class="bold">{{ money(g.amount) }}</span>
          </div>
          <div class="list">
            <div v-for="b in g.bills" :key="b.id" class="list-row bill">
              <div class="grow">
                <div class="title">{{ b.label }} <span class="muted small">· {{ time(b.paid_at) }} · {{ b.invoice_no }}</span></div>
                <div class="small muted items">{{ b.items }}</div>
                <div class="row wrap paid">
                  <span v-for="(m, i) in b.methods" :key="i" class="badge" :class="{ solid: m.method === 'cash' }">{{ methodLabel(m.method) }} {{ money(m.amount) }}</span>
                </div>
              </div>
              <div class="amt">
                <div class="bold">{{ money(b.shown) }}</div>
                <div v-if="mode !== 'all' && b.shown !== b.total" class="small muted">of {{ money(b.total) }}</div>
              </div>
            </div>
          </div>
        </div>
        <p v-if="data.truncated" class="hint">Showing the first {{ num(data.bills.length) }} of {{ num(data.matched.bills) }} bills. Download the CSV for all of them.</p>
      </template>
    </ReportPanel>
  </div>
</template>

<style scoped>
.chips { display: flex; gap: 8px; flex-wrap: wrap; }
.chip { padding: 8px 18px; border-radius: 999px; white-space: nowrap; cursor: pointer; font-weight: 600; min-height: 40px; background: var(--c-surface); border: 1px solid var(--c-border-strong); }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }

.dayrow { width: 100%; background: transparent; border: 0; border-bottom: 1px solid var(--c-border); text-align: left; cursor: pointer; flex-wrap: nowrap; }
.dayrow.on { background: var(--c-surface-alt); box-shadow: inset 3px 0 0 var(--c-primary); }
.dayrow.foot { cursor: default; font-weight: 800; background: var(--c-surface-alt); border-bottom: 0; }
.colhead { display: flex; gap: 12px; padding: 8px 16px; color: var(--c-text-muted); border-bottom: 1px solid var(--c-border); }
.cell { min-width: 96px; text-align: right; font-variant-numeric: tabular-nums; display: flex; flex-direction: column; }
.lbl { display: none; font-size: 11px; font-weight: 600; color: var(--c-text-muted); }
.dayhead { display: flex; align-items: center; gap: 10px; border-radius: 14px 14px 0 0; }
.bill { align-items: flex-start; }
.items { margin-top: 2px; overflow-wrap: anywhere; }
.paid { margin-top: 6px; gap: 6px; }
.amt { text-align: right; white-space: nowrap; font-variant-numeric: tabular-nums; }

@media (max-width: 640px) {
  .colhead { display: none; } /* on a phone each amount carries its own label */
  .dayrow { flex-wrap: wrap; row-gap: 6px; }
  .dayrow .grow { flex-basis: 100%; }
  .cell { min-width: 0; flex: 1; text-align: left; }
  .lbl { display: block; }
}
</style>
