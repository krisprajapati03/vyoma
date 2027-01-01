<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import BarChart from './BarChart.vue'
import { money, num, hourLabel } from './reportUtil'

defineProps({ from: String, to: String })
const hours = (d) => d.hours.map((h) => ({ label: hourLabel(h.hour), value: h.sales, title: `${hourLabel(h.hour)}: ${money(h.sales)} (${h.bills} bills)` }))
const days = (d) => d.weekdays.map((w) => ({ label: w.name.slice(0, 3), value: w.sales, title: `${w.name}: ${money(w.sales)} (${w.bills} bills)` }))
const dayCols = [
  { key: 'name', label: 'Day', strong: true },
  { key: 'days', label: 'Days in range', align: 'right', fmt: num },
  { key: 'bills', label: 'Bills', align: 'right', fmt: num },
  { key: 'sales', label: 'Sales', align: 'right', fmt: money },
  { key: 'avg_per_day', label: 'Average per day', align: 'right', fmt: money },
]
const best = (d) => [...d.weekdays].sort((a, b) => b.avg_per_day - a.avg_per_day)[0]
const tiles = (d) => [
  { label: 'Peak hour', value: d.peak_hour == null ? '-' : `${hourLabel(d.peak_hour)} to ${hourLabel((d.peak_hour + 1) % 24)}`, sub: 'Highest sales (India time)' },
  { label: 'Best weekday', value: best(d).avg_per_day > 0 ? best(d).name : '-', sub: best(d).avg_per_day > 0 ? money(best(d).avg_per_day) + ' per day on average' : '' },
]
</script>

<template>
  <ReportPanel path="/reports/hourly" :from="from" :to="to" :is-empty="(d) => d.peak_hour == null">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <div class="card pad"><h3 class="ch">Sales by hour of day</h3><BarChart :items="hours(data)" :format="money" :highlight="data.peak_hour ?? -1" /></div>
      <div class="card pad"><h3 class="ch">Sales by day of week</h3><BarChart :items="days(data)" :format="money" /></div>
      <ReportTable :columns="dayCols" :rows="data.weekdays" />
    </template>
  </ReportPanel>
</template>

<style scoped>
.ch { margin-bottom: 8px; }
</style>
