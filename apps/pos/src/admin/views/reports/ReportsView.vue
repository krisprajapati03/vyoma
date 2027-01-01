<script setup>
// Reports landing page: one date range (presets or custom) shared by every report tab.
import { ref, computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SummaryTab from './SummaryTab.vue'
import RegisterTab from './RegisterTab.vue'
import ItemsTab from './ItemsTab.vue'
import PaymentsTab from './PaymentsTab.vue'
import GstTab from './GstTab.vue'
import HourlyTab from './HourlyTab.vue'
import StaffTab from './StaffTab.vue'
import ShiftsTab from './ShiftsTab.vue'
import DiscountsTab from './DiscountsTab.vue'
import ProfitTab from './ProfitTab.vue'
import { presetRange, matchPreset, isDate, daysBetween, todayIST, downloadExportZip } from './reportUtil'
import { useToast } from '@shared/stores/toast'

const route = useRoute()
const router = useRouter()
const toast = useToast()

const tabs = [
  { key: 'summary', label: 'Sales', comp: SummaryTab },
  { key: 'register', label: 'Daily bills', comp: RegisterTab },
  { key: 'items', label: 'Items', comp: ItemsTab },
  { key: 'payments', label: 'Payments', comp: PaymentsTab },
  { key: 'gst', label: 'GST', comp: GstTab },
  { key: 'hourly', label: 'Peak hours', comp: HourlyTab },
  { key: 'staff', label: 'Staff', comp: StaffTab },
  { key: 'shifts', label: 'Cash shifts', comp: ShiftsTab },
  { key: 'discounts', label: 'Discounts', comp: DiscountsTab },
  { key: 'profit', label: 'Profit', comp: ProfitTab },
]
const presets = [
  { key: 'today', label: 'Today' },
  { key: 'yesterday', label: 'Yesterday' },
  { key: '7d', label: '7 days' },
  { key: 'month', label: 'This month' },
  { key: 'lastmonth', label: 'Last month' },
  { key: 'custom', label: 'Custom' },
]

const q = route.query
const startTab = tabs.some((t) => t.key === q.tab) ? q.tab : 'summary'
const startRange = isDate(q.from) && isDate(q.to) && q.from <= q.to && daysBetween(q.from, q.to) <= 366 ? { from: q.from, to: q.to } : presetRange('7d')

const tab = ref(startTab)
const range = ref(startRange)
const preset = ref(matchPreset(startRange.from, startRange.to))
const custom = ref({ ...startRange })
const customError = ref('')

const current = computed(() => tabs.find((t) => t.key === tab.value) || tabs[0])

watch([tab, range], () => {
  router.replace({ query: { tab: tab.value, from: range.value.from, to: range.value.to } })
}, { deep: true, immediate: true })

function pick(key) {
  customError.value = ''
  preset.value = key
  if (key === 'custom') { custom.value = { ...range.value }; return }
  range.value = presetRange(key)
}
function applyCustom() {
  const { from, to } = custom.value
  if (!isDate(from) || !isDate(to)) { customError.value = 'Pick both dates.'; return }
  if (from > to) { customError.value = 'The start date must not be after the end date.'; return }
  if (daysBetween(from, to) > 366) { customError.value = 'Please pick at most 366 days.'; return }
  customError.value = ''
  range.value = { from, to }
}
const maxDate = todayIST()

const exporting = ref(false)
async function exportAll() {
  exporting.value = true
  try { await downloadExportZip(range.value.from, range.value.to) } catch (e) { toast.error(e.message) } finally { exporting.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Reports</h1></div>

    <div class="card pad stack">
      <div class="row wrap">
        <div class="chips" role="group" aria-label="Date range">
          <button v-for="p in presets" :key="p.key" class="chip" :class="{ on: preset === p.key }" @click="pick(p.key)">{{ p.label }}</button>
        </div>
        <span class="spacer" />
        <button class="btn btn-outline btn-sm" :disabled="exporting" @click="exportAll">{{ exporting ? 'Preparing...' : 'Export all (ZIP)' }}</button>
      </div>
      <form v-if="preset === 'custom'" class="custom" @submit.prevent="applyCustom">
        <label class="field"><span class="label">From</span><input class="input" type="date" v-model="custom.from" :max="maxDate" required /></label>
        <label class="field"><span class="label">To</span><input class="input" type="date" v-model="custom.to" :max="maxDate" required /></label>
        <button class="btn">Show</button>
      </form>
      <p v-if="customError" class="error-text">{{ customError }}</p>
    </div>

    <div class="tabs" role="tablist">
      <button v-for="t in tabs" :key="t.key" class="tabbtn" :class="{ on: tab === t.key }" role="tab" :aria-selected="tab === t.key" @click="tab = t.key">{{ t.label }}</button>
    </div>

    <component :is="current.comp" :key="current.key" :from="range.from" :to="range.to" />
  </div>
</template>

<style scoped>
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chip {
  min-height: 40px; padding: 8px 14px; border-radius: 999px; cursor: pointer; font-weight: 600;
  background: var(--c-surface); color: var(--c-text); border: 1px solid var(--c-border-strong);
}
.chip:hover { background: var(--c-hover); }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.custom { display: flex; flex-wrap: wrap; gap: 12px; align-items: flex-end; }
.custom .field { flex: 1 1 140px; min-width: 0; }
.tabs { display: flex; gap: 4px; overflow-x: auto; border-bottom: 1px solid var(--c-border); max-width: 100%; }
.tabbtn {
  flex-shrink: 0; min-height: 40px; padding: 8px 14px; background: transparent; border: 0; border-bottom: 3px solid transparent;
  color: var(--c-text-muted); font-weight: 700; cursor: pointer;
}
.tabbtn:hover { color: var(--c-text); }
.tabbtn.on { color: var(--c-text); border-bottom-color: var(--c-primary); }
</style>
