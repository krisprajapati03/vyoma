<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import { money, num } from './reportUtil'

defineProps({ from: String, to: String })
const cols = [
  { key: 'name', label: 'Staff', strong: true },
  { key: 'orders', label: 'Orders taken', align: 'right', fmt: num },
  { key: 'sales', label: 'Sales', align: 'right', fmt: money },
  { key: 'average_bill', label: 'Average bill', align: 'right', fmt: money },
  { key: 'discounts', label: 'Discounts on these', align: 'right', fmt: money },
  { key: 'bills_made', label: 'Bills generated', align: 'right', fmt: num },
  { key: 'billed_amount', label: 'Amount billed', align: 'right', fmt: money },
]
</script>

<template>
  <ReportPanel path="/reports/staff" :from="from" :to="to" :is-empty="(d) => d.staff.length === 0">
    <template #default="{ data }">
      <p class="muted small">Orders taken counts paid orders created by the person. Bills generated counts the bills they made at the billing counter.</p>
      <ReportTable :columns="cols" :rows="data.staff" :total="data.totals" />
    </template>
  </ReportPanel>
</template>
