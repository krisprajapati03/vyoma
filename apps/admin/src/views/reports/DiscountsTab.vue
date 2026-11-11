<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import { money, num, fmtDateTime } from './reportUtil'

defineProps({ from: String, to: String })
const userCols = [
  { key: 'name', label: 'Given by', strong: true },
  { key: 'bills', label: 'Bills', align: 'right', fmt: num },
  { key: 'amount', label: 'Discount', align: 'right', fmt: money },
]
const billCols = [
  { key: 'invoice_no', label: 'Invoice no', strong: true },
  { key: 'paid_at', label: 'Paid', fmt: fmtDateTime },
  { key: 'given_by', label: 'Given by' },
  { key: 'discount_type', label: 'Type', fmt: (v, r) => (v === 'percent' ? `${r.discount_value / 100}%` : 'Flat') },
  { key: 'discount_amount', label: 'Discount', align: 'right', fmt: money, strong: true },
  { key: 'subtotal', label: 'Bill subtotal', align: 'right', fmt: money },
  { key: 'total', label: 'Bill total', align: 'right', fmt: money },
]
const tiles = (d) => [
  { label: 'Total discount', value: money(d.totals.discount) },
  { label: 'Bills with discount', value: num(d.totals.bills) },
  { label: 'Share of subtotal', value: d.totals.subtotal ? `${(d.totals.discount * 100 / d.totals.subtotal).toFixed(1)}%` : '-', sub: 'On those bills' },
]
</script>

<template>
  <ReportPanel path="/reports/discounts" :from="from" :to="to" :is-empty="(d) => d.bills.length === 0" empty-text="No discounts were given in this period.">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <h3>By person</h3>
      <ReportTable :columns="userCols" :rows="data.by_user" />
      <h3>Bills</h3>
      <ReportTable :columns="billCols" :rows="data.bills" :limit="300" />
    </template>
  </ReportPanel>
</template>
