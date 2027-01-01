<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { monthLabel, dateLabel, days } from './common.js'

const route = useRoute()
const d = ref(null)
const error = ref('')
const loading = ref(true)
const size = ref('a5') // a5 | 80mm

onMounted(async () => {
  try { d.value = await api(`/payroll/${route.params.id}`) }
  catch (e) { error.value = e.message } finally { loading.value = false }
})

let styleEl
function print() {
  styleEl = document.createElement('style')
  styleEl.textContent = size.value === 'r80' ? '@page { size: 80mm auto; margin: 3mm; }' : '@page { size: A5; margin: 10mm; }'
  document.head.appendChild(styleEl)
  window.print()
}
onBeforeUnmount(() => styleEl?.remove())
</script>

<template>
  <div class="page">
    <div class="page-head noprint">
      <h1>Payslip</h1>
      <router-link class="btn btn-outline" to="/payroll">Back to payroll</router-link>
      <select class="input sz" v-model="size" aria-label="Paper size"><option value="a5">A5 paper</option><option value="r80">80mm roll</option></select>
      <button class="btn" :disabled="!d" @click="print">Print</button>
    </div>

    <p v-if="loading" class="empty">Loading...</p>
    <p v-else-if="error" class="card pad error-text">{{ error }}</p>
    <div v-else class="paperwrap">
      <article class="slip" :class="size">
        <header class="c">
          <div class="brand">{{ d.brand_name }}</div>
          <div>{{ d.outlet_name }}</div>
          <div v-if="d.outlet_address" class="sm">{{ d.outlet_address }}</div>
          <div v-if="d.outlet_phone" class="sm">Ph: {{ d.outlet_phone }}</div>
        </header>
        <h2 class="c">PAYSLIP · {{ monthLabel(d.line.month) }}</h2>
        <hr />
        <div class="kv"><span>Employee</span><b>{{ d.line.employee_name }}</b></div>
        <div v-if="d.line.designation" class="kv"><span>Designation</span><span>{{ d.line.designation }}</span></div>
        <div v-if="d.joining_date" class="kv"><span>Joined</span><span>{{ d.joining_date }}</span></div>
        <div class="kv"><span>Salary</span><span>{{ formatINR(d.line.base_salary) }} {{ d.line.salary_type === 'monthly' ? 'per month' : 'per day' }}</span></div>
        <hr />
        <div class="kv"><span>Days in month</span><span>{{ d.line.days_in_month }}</span></div>
        <div class="kv"><span>Present</span><span>{{ d.line.present_days }}</span></div>
        <div class="kv"><span>Half days</span><span>{{ d.line.half_days }}</span></div>
        <div class="kv"><span>Leave {{ d.line.salary_type === 'monthly' ? '(paid)' : '(unpaid)' }}</span><span>{{ d.line.leave_days }}</span></div>
        <div class="kv"><span>Absent / not marked</span><span>{{ d.line.absent_days }} / {{ d.line.unmarked_days }}</span></div>
        <div class="kv"><span>Payable days</span><b>{{ days(d.line.payable_days) }}</b></div>
        <hr />
        <div class="kv"><span>Base pay</span><span>{{ formatINR(d.line.base_pay) }}</span></div>
        <div class="kv"><span>Bonus</span><span>+ {{ formatINR(d.line.bonus) }}</span></div>
        <div class="kv"><span>Deductions</span><span>- {{ formatINR(d.line.deductions) }}</span></div>
        <div class="kv"><span>Advance recovery</span><span>- {{ formatINR(d.line.advance_recovery) }}</span></div>
        <hr class="strong" />
        <div class="kv total"><span>NET PAY</span><b>{{ formatINR(d.line.net_pay) }}</b></div>
        <hr class="strong" />
        <div v-if="d.line.note" class="sm">Note: {{ d.line.note }}</div>
        <div v-if="d.line.status === 'paid'" class="sm">Paid on {{ dateLabel(d.line.paid_on) }} via {{ d.line.paid_via.toUpperCase() }}</div>
        <div v-else class="sm"><b>DRAFT</b> · not paid yet</div>
        <div v-if="d.line.advance_outstanding > 0" class="sm">Advance balance pending: {{ formatINR(d.line.advance_outstanding) }}</div>
        <div class="sign"><span>Employer</span><span>Employee</span></div>
      </article>
    </div>
  </div>
</template>

<style scoped>
.sz { width: auto; }
.paperwrap { display: flex; justify-content: center; overflow-x: auto; }
.slip { background: var(--c-paper); color: var(--c-paper-ink); border: 1px solid var(--c-border-strong); padding: 18px; font-family: ui-monospace, Menlo, Consolas, monospace; font-size: 13px; line-height: 1.5; width: 100%; max-width: 148mm; }
.slip.r80 { max-width: 80mm; font-size: 12px; padding: 10px; }
.c { text-align: center; }
.brand { font-size: 18px; font-weight: 800; }
h2 { font-size: 14px; margin: 8px 0; }
.sm { font-size: 11px; }
hr { border: 0; border-top: 1px dashed var(--c-paper-ink); margin: 8px 0; }
hr.strong { border-top-style: solid; }
.kv { display: flex; justify-content: space-between; gap: 10px; }
.kv > :last-child { text-align: right; }
.total { font-size: 16px; }
.sign { display: flex; justify-content: space-between; margin-top: 36px; border-top: 0; font-size: 11px; }
.sign span { border-top: 1px solid var(--c-paper-ink); padding-top: 3px; min-width: 40%; text-align: center; }
</style>

<style>
@media print {
  body:has(.slip) * { visibility: hidden; }
  body:has(.slip) .slip, body:has(.slip) .slip * { visibility: visible; }
  .slip { position: absolute; left: 0; top: 0; border: 0 !important; width: 100% !important; max-width: none !important; padding: 0 !important; }
  .noprint { display: none !important; }
}
</style>
