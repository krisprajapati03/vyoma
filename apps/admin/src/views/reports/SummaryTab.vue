<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import BarChart from './BarChart.vue'
import { money, num, fmtDay, fmtRange } from './reportUtil'

defineProps({ from: String, to: String })
const cols = [
  { key: 'date', label: 'Date', fmt: (v) => (/^\d/.test(v) ? fmtDay(v) : v) },
  { key: 'bills', label: 'Bills', align: 'right', fmt: num },
  { key: 'subtotal', label: 'Subtotal', align: 'right', fmt: money },
  { key: 'discount', label: 'Discount', align: 'right', fmt: money },
  { key: 'service_charge', label: 'Service charge', align: 'right', fmt: money },
  { key: 'taxable', label: 'Taxable', align: 'right', fmt: money },
  { key: 'cgst', label: 'CGST', align: 'right', fmt: money },
  { key: 'sgst', label: 'SGST', align: 'right', fmt: money },
  { key: 'round_off', label: 'Round-off', align: 'right', fmt: money },
  { key: 'total', label: 'Total', align: 'right', fmt: money, strong: true },
]
const change = (p) => (p.total_change_pct == null ? 'No sales in the previous period' : `${p.total_change_pct > 0 ? '+' : ''}${p.total_change_pct}% vs ${fmtRange(p.from, p.to)}`)
const chart = (d) => d.days.map((x) => ({ label: fmtDay(x.date), value: x.total, title: `${fmtDay(x.date)}: ${money(x.total)} (${x.bills} bills)` }))
const tiles = (d) => [
  { label: 'Total sales', value: money(d.totals.total), sub: change(d.previous) },
  { label: 'Bills', value: num(d.totals.bills), sub: d.previous.bills_change_pct == null ? '' : `${d.previous.bills_change_pct > 0 ? '+' : ''}${d.previous.bills_change_pct}% vs previous` },
  { label: 'Average bill', value: money(d.average_bill) },
  { label: 'Discounts', value: money(d.totals.discount) },
]
const isEmpty = (d) => d.totals.bills === 0
</script>

<template>
  <ReportPanel path="/reports/summary" :from="from" :to="to" :is-empty="isEmpty">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <div v-if="data.days.length > 1" class="card pad"><h3 class="ch">Sales per day</h3><BarChart :items="chart(data)" :format="money" /></div>
      <ReportTable :columns="cols" :rows="data.days" :total="data.totals" />
    </template>
  </ReportPanel>
</template>

<style scoped>
.ch { margin-bottom: 8px; }
</style>
