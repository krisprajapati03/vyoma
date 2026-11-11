<script setup>
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import { money, num, rateLabel, fmtDay } from './reportUtil'

defineProps({ from: String, to: String })
const rateCols = [
  { key: 'rate_bp', label: 'GST rate', fmt: (v, r) => (r.label ? r.label : rateLabel(v)), strong: true },
  { key: 'bills', label: 'Invoices', align: 'right', fmt: num },
  { key: 'taxable', label: 'Taxable value', align: 'right', fmt: money },
  { key: 'cgst', label: 'CGST', align: 'right', fmt: money },
  { key: 'sgst', label: 'SGST', align: 'right', fmt: money },
  { key: 'total_tax', label: 'Total tax', align: 'right', fmt: money },
]
const otherCols = [
  { key: 'label', label: 'Line', strong: true },
  { key: 'bills', label: 'Bills', align: 'right', fmt: num },
  { key: 'amount', label: 'Amount', align: 'right', fmt: money },
]
const regCols = [
  { key: 'invoice_no', label: 'Invoice no', strong: true },
  { key: 'date', label: 'Date', fmt: fmtDay },
  { key: 'document_type', label: 'Document', fmt: (v) => (v === 'bill_of_supply' ? 'Bill of supply' : 'Tax invoice') },
  { key: 'gst_rate_bp', label: 'Rate', align: 'right', fmt: rateLabel },
  { key: 'taxable', label: 'Taxable', align: 'right', fmt: money },
  { key: 'cgst', label: 'CGST', align: 'right', fmt: money },
  { key: 'sgst', label: 'SGST', align: 'right', fmt: money },
  { key: 'non_gst', label: 'Non-GST', align: 'right', fmt: money },
  { key: 'total', label: 'Total', align: 'right', fmt: money },
]
const total = (d) => ({ rate_bp: 0, label: 'Total', ...d.totals })
const tiles = (d) => [
  { label: 'Taxable value', value: money(d.totals.taxable) },
  { label: 'Total GST', value: money(d.totals.total_tax), sub: `CGST ${money(d.totals.cgst)} + SGST ${money(d.totals.sgst)}` },
  { label: 'Invoices', value: num(d.invoices.length) },
]
</script>

<template>
  <ReportPanel path="/reports/gst" :from="from" :to="to" :is-empty="(d) => d.invoices.length === 0">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <h3>Tax by rate (tax invoices)</h3>
      <ReportTable :columns="rateCols" :rows="data.rates" :total="total(data)" />
      <h3>Without GST</h3>
      <ReportTable :columns="otherCols" :rows="[data.bill_of_supply, data.non_gst]" />
      <h3>Invoice register</h3>
      <p class="muted small">Every paid invoice in the period, ready for GSTR-1 preparation. The CSV has all columns.</p>
      <ReportTable :columns="regCols" :rows="data.invoices" :limit="300" />
    </template>
  </ReportPanel>
</template>
