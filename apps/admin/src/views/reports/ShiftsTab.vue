<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import { money, fmtDateTime } from './reportUtil'

defineProps({ from: String, to: String })
const signed = (v) => (v == null ? 'Shift open' : v === 0 ? 'Matches' : `${v > 0 ? 'Extra ' : 'Short '}${money(Math.abs(v))}`)
const cols = [
  { key: 'opened_by', label: 'Cashier', strong: true },
  { key: 'opened_at', label: 'Opened', fmt: fmtDateTime },
  { key: 'closed_at', label: 'Closed', fmt: (v) => (v ? fmtDateTime(v) : 'Still open') },
  { key: 'opening_cash', label: 'Opening cash', align: 'right', fmt: money },
  { key: 'cash_sales', label: 'Cash sales', align: 'right', fmt: money },
  { key: 'upi_sales', label: 'UPI', align: 'right', fmt: money },
  { key: 'card_sales', label: 'Card', align: 'right', fmt: money },
  { key: 'expected_cash', label: 'Expected cash', align: 'right', fmt: money },
  { key: 'closing_cash', label: 'Counted cash', align: 'right', fmt: (v) => (v == null ? '-' : money(v)) },
  { key: 'difference', label: 'Difference', align: 'right', fmt: signed, strong: true },
]
const tiles = (d) => [
  { label: 'Shifts', value: String(d.shifts.length) },
  { label: 'Cash sales', value: money(d.totals.cash_sales) },
  { label: 'Cash difference', value: signed(d.totals.difference), sub: 'Closed shifts only' },
]
</script>

<template>
  <ReportPanel path="/reports/shifts" :from="from" :to="to" :is-empty="(d) => d.shifts.length === 0" empty-text="No cash shifts were opened in this period.">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <p class="muted small">Expected cash = opening cash + cash payments taken in the shift. Difference = counted cash minus expected cash.</p>
      <ReportTable :columns="cols" :rows="data.shifts" />
    </template>
  </ReportPanel>
</template>
