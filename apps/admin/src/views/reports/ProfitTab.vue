<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import { money, num } from './reportUtil'

defineProps({ from: String, to: String })
const cols = [
  { key: 'category', label: 'Expense category', strong: true },
  { key: 'entries', label: 'Entries', align: 'right', fmt: num },
  { key: 'amount', label: 'Amount', align: 'right', fmt: money },
]
const tiles = (d) => [
  { label: 'Net sales', value: money(d.net_sales), sub: 'Taxable value + non-GST items, without GST' },
  { label: 'Expenses', value: money(d.expenses_total) },
  { label: 'Profit', value: money(d.profit), sub: d.margin_pct == null ? '' : `${d.margin_pct}% of net sales` },
]
</script>

<template>
  <ReportPanel path="/reports/profit" :from="from" :to="to" :is-empty="() => false">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <div class="card pad stack">
        <div class="row"><span>Sales (taxable value)</span><span class="spacer" /><span>{{ money(data.taxable_sales) }}</span></div>
        <div class="row"><span>Sales (non-GST items)</span><span class="spacer" /><span>{{ money(data.non_gst_sales) }}</span></div>
        <div class="row"><span>Expenses</span><span class="spacer" /><span>- {{ money(data.expenses_total) }}</span></div>
        <div class="row bold"><span>Profit</span><span class="spacer" /><span>{{ money(data.profit) }}</span></div>
      </div>
      <p v-if="!data.expenses_available" class="muted small">Expenses are not available yet, so profit equals net sales.</p>
      <p v-else-if="!data.expenses.length" class="muted small">No expenses were recorded in this period.</p>
      <ReportTable v-else :columns="cols" :rows="data.expenses" :total="{ category: 'Total', entries: data.expenses.reduce((a, e) => a + e.entries, 0), amount: data.expenses_total }" />
      <p class="muted small">Sales here exclude GST (GST is not your income). Bills are counted on the day they were paid.</p>
    </template>
  </ReportPanel>
</template>
