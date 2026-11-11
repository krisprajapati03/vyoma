<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import BarChart from './BarChart.vue'
import { money, num, pct, methodLabel } from './reportUtil'

defineProps({ from: String, to: String })
const cols = [
  { key: 'method', label: 'Mode', fmt: methodLabel, strong: true },
  { key: 'count', label: 'Payments', align: 'right', fmt: num },
  { key: 'bills', label: 'Bills', align: 'right', fmt: num },
  { key: 'amount', label: 'Amount', align: 'right', fmt: money },
  { key: 'share_pct', label: 'Share', align: 'right', fmt: pct },
]
const chart = (d) => d.modes.map((m) => ({ label: methodLabel(m.method), value: m.amount }))
const tiles = (d) => [
  { label: 'Collected', value: money(d.total) },
  { label: 'Bills paid', value: num(d.bills) },
  { label: 'Split payments', value: num(d.split_bills), sub: 'Bills paid with more than one mode' },
]
</script>

<template>
  <ReportPanel path="/reports/payments" :from="from" :to="to" :is-empty="(d) => d.bills === 0">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <div class="card pad"><BarChart :items="chart(data)" :format="money" /></div>
      <ReportTable :columns="cols" :rows="data.modes" />
    </template>
  </ReportPanel>
</template>
