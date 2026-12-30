<script setup>
import { ref, computed, watch, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { todayStr, thisMonth, shiftMonth, monthLabel, PAY_MODES, days } from './common.js'

const toast = useToast()
const router = useRouter()
const month = ref(shiftMonth(thisMonth(), -1)) // payroll is usually run for the month that just ended
const data = ref({ lines: [], total_net: 0, total_paid: 0, draft_count: 0, days_in_month: 0 })
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const edit = ref(null)
const pay = ref(null)
const removing = ref(null)
const rules = ref(false)

async function load() {
  loading.value = true; error.value = ''
  try { data.value = await api(`/payroll?month=${month.value}`) }
  catch (e) { error.value = e.message } finally { loading.value = false }
}
watch(month, load)
onMounted(load)
const canNext = computed(() => month.value < thisMonth())

async function generate(refresh) {
  busy.value = true
  try {
    const r = await api('/payroll/generate', { method: 'POST', body: { month: month.value, refresh } })
    toast.ok(refresh ? `${r.refreshed} updated, ${r.created} added` : `${r.created} payslips created`)
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

const openEdit = (l) => { edit.value = { ...l, bonusR: toRupees(l.bonus) || '0', dedR: toRupees(l.deductions) || '0', recR: toRupees(l.advance_recovery) || '0' } }
const editNet = computed(() => {
  const e = edit.value
  return e ? e.base_pay + toPaise(e.bonusR || 0) - toPaise(e.dedR || 0) - toPaise(e.recR || 0) : 0
})
async function saveEdit() {
  const e = edit.value
  if (editNet.value < 0) return toast.error('Deductions and advance recovery are more than the pay')
  busy.value = true
  try {
    await api(`/payroll/${e.id}`, { method: 'PUT', body: { bonus: toPaise(e.bonusR || 0), deductions: toPaise(e.dedR || 0), advance_recovery: toPaise(e.recR || 0), note: e.note } })
    toast.ok('Payslip updated'); edit.value = null; await load()
  } catch (err) { toast.error(err.message) } finally { busy.value = false }
}
const openPay = (l) => { pay.value = { line: l, paid_on: todayStr(), paid_via: 'cash', create_expense: true } }
async function savePay() {
  const p = pay.value
  busy.value = true
  try {
    await api(`/payroll/${p.line.id}/pay`, { method: 'POST', body: { paid_on: p.paid_on, paid_via: p.paid_via, create_expense: p.create_expense } })
    toast.ok('Marked as paid'); pay.value = null; await load()
  } catch (err) { toast.error(err.message) } finally { busy.value = false }
}
async function confirmRemove() {
  busy.value = true
  try { await api(`/payroll/${removing.value.id}`, { method: 'DELETE' }); toast.ok('Payslip removed'); await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false; removing.value = null }
}
const slip = (l) => router.push(`/payroll/${l.id}/payslip`)
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Payroll</h1>
      <button class="btn btn-outline" @click="rules = true">How salary is worked out</button>
    </div>

    <div class="card pad row datebar">
      <button class="btn btn-outline" aria-label="Previous month" @click="month = shiftMonth(month, -1)">‹</button>
      <div class="grow center bold">{{ monthLabel(month) }}</div>
      <button class="btn btn-outline" aria-label="Next month" :disabled="!canNext" @click="month = shiftMonth(month, 1)">›</button>
    </div>

    <p v-if="error" class="card pad error-text">{{ error }} <button class="btn btn-outline btn-sm" @click="load">Retry</button></p>
    <p v-else-if="loading" class="empty">Loading...</p>
    <template v-else>
      <div class="card pad row wrap">
        <div class="grow sum">
          <div class="muted small">Net pay this month</div>
          <div class="big">{{ formatINR(data.total_net) }}</div>
          <div class="muted small">Paid {{ formatINR(data.total_paid) }} · {{ data.draft_count }} draft</div>
        </div>
        <button class="btn" :disabled="busy" @click="generate(false)">{{ data.lines.length ? 'Add missing employees' : 'Generate payroll' }}</button>
        <button v-if="data.draft_count" class="btn btn-outline" :disabled="busy" @click="generate(true)">Refresh from attendance</button>
      </div>

      <div v-if="!data.lines.length" class="card empty">No payroll for this month yet. Mark attendance first, then tap "Generate payroll".</div>
      <div v-else class="stack">
        <div v-for="l in data.lines" :key="l.id" class="card pad stack line">
          <div class="row">
            <div class="grow">
              <div class="title bold">{{ l.employee_name }} <span class="badge" :class="{ solid: l.status === 'paid' }">{{ l.status === 'paid' ? 'Paid' : 'Draft' }}</span></div>
              <div class="muted small">{{ l.designation || '—' }} · {{ l.salary_type === 'monthly' ? `${formatINR(l.base_salary)} / month` : `${formatINR(l.base_salary)} / day` }}</div>
            </div>
            <div class="right"><div class="net">{{ formatINR(l.net_pay) }}</div><div class="muted small">Net pay</div></div>
          </div>
          <div class="muted small">
            Present {{ l.present_days }} · Half {{ l.half_days }} · Leave {{ l.leave_days }}{{ l.salary_type === 'monthly' ? ' (paid)' : ' (unpaid)' }} · Absent {{ l.absent_days }}
            <b v-if="l.unmarked_days"> · {{ l.unmarked_days }} days not marked (unpaid)</b>
          </div>
          <div class="calc small">
            <span>Payable days <b>{{ days(l.payable_days) }}</b></span>
            <span>Base pay <b>{{ formatINR(l.base_pay) }}</b></span>
            <span>Bonus <b>+ {{ formatINR(l.bonus) }}</b></span>
            <span>Deductions <b>- {{ formatINR(l.deductions) }}</b></span>
            <span>Advance recovery <b>- {{ formatINR(l.advance_recovery) }}</b></span>
          </div>
          <div v-if="l.status === 'draft' && l.advance_outstanding > 0" class="small muted">Advance still pending: {{ formatINR(l.advance_outstanding) }}</div>
          <div v-if="l.status === 'paid'" class="small muted">Paid on {{ l.paid_on }} via {{ l.paid_via.toUpperCase() }}</div>
          <div class="row wrap actions">
            <button v-if="l.status === 'draft'" class="btn btn-outline btn-sm" @click="openEdit(l)">Edit</button>
            <button v-if="l.status === 'draft'" class="btn btn-sm" @click="openPay(l)">Mark paid</button>
            <button class="btn btn-outline btn-sm" @click="slip(l)">Payslip</button>
            <button v-if="l.status === 'draft'" class="btn btn-ghost btn-sm" @click="removing = l">Remove</button>
          </div>
        </div>
      </div>
    </template>

    <Modal v-if="edit" :title="`Edit payslip · ${edit.employee_name}`" @close="edit = null">
      <form class="stack" id="lineform" @submit.prevent="saveEdit">
        <div class="muted small">Base pay {{ formatINR(edit.base_pay) }} for {{ days(edit.payable_days) }} days. Advance pending {{ formatINR(edit.advance_outstanding) }}.</div>
        <div class="form-grid">
          <label class="field"><span class="label">Bonus (₹)</span><input class="input" type="number" inputmode="decimal" step="0.01" min="0" v-model="edit.bonusR" /></label>
          <label class="field"><span class="label">Deductions (₹)</span><input class="input" type="number" inputmode="decimal" step="0.01" min="0" v-model="edit.dedR" /></label>
          <label class="field"><span class="label">Recover advance (₹)</span><input class="input" type="number" inputmode="decimal" step="0.01" min="0" :max="edit.advance_outstanding / 100" v-model="edit.recR" /></label>
          <label class="field"><span class="label">Note</span><input class="input" v-model="edit.note" maxlength="300" placeholder="Optional" /></label>
        </div>
        <div class="card pad"><span class="muted small">Net pay</span> <span class="net">{{ formatINR(editNet) }}</span></div>
      </form>
      <template #footer><button class="btn btn-outline" @click="edit = null">Cancel</button><button class="btn" form="lineform" :disabled="busy">Save</button></template>
    </Modal>

    <Modal v-if="pay" :title="`Pay ${pay.line.employee_name}`" @close="pay = null">
      <form class="stack" id="payform" @submit.prevent="savePay">
        <p>Pay <b>{{ formatINR(pay.line.net_pay) }}</b> for {{ monthLabel(month) }}. After this the payslip is locked.<span v-if="pay.line.advance_recovery"> {{ formatINR(pay.line.advance_recovery) }} will be recovered from the advance balance.</span></p>
        <div class="form-grid">
          <label class="field"><span class="label">Paid on</span><input class="input" type="date" v-model="pay.paid_on" :max="todayStr()" required /></label>
          <label class="field"><span class="label">Paid via</span>
            <select class="input" v-model="pay.paid_via"><option v-for="m in PAY_MODES" :key="m.v" :value="m.v">{{ m.t }}</option></select>
          </label>
        </div>
        <label class="check"><input type="checkbox" v-model="pay.create_expense" /> Also add this to Expenses (category Salary)</label>
      </form>
      <template #footer><button class="btn btn-outline" @click="pay = null">Cancel</button><button class="btn" form="payform" :disabled="busy">Confirm paid</button></template>
    </Modal>

    <Modal v-if="rules" title="How salary is worked out" @close="rules = false">
      <ul class="rules stack">
        <li>Present counts as 1 day. Half day counts as 0.5 day. Absent counts as 0. A day with no attendance mark counts as 0 (unpaid).</li>
        <li><b>Monthly salary:</b> leave is <b>paid</b> (counts as 1 day). Base pay = monthly salary × payable days ÷ days in the month, never more than the salary.</li>
        <li><b>Daily wage:</b> leave is <b>unpaid</b>. Base pay = daily wage × payable days.</li>
        <li>Net pay = base pay + bonus − deductions − advance recovery.</li>
        <li>Advance recovery can be any amount up to the pending advance. It is deducted from the advance balance when you mark the payslip paid.</li>
        <li>Paid payslips are locked and cannot be edited or removed.</li>
      </ul>
    </Modal>

    <ConfirmModal v-if="removing" title="Remove payslip"
      :message="`Remove the draft payslip of ${removing.employee_name}? You can generate it again.`"
      confirm-text="Remove" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.center { text-align: center; }
.sum { flex: 1 1 220px; }
.wrap { flex-wrap: wrap; }
.datebar { gap: 10px; }
.big { font-size: 28px; font-weight: 800; }
.net { font-size: 20px; font-weight: 800; }
.right { text-align: right; flex-shrink: 0; }
.calc { display: flex; flex-wrap: wrap; gap: 6px 16px; padding: 8px 10px; border: 1px solid var(--c-border); border-radius: 10px; background: var(--c-surface-alt); }
.actions { gap: 8px; }
.rules { padding-left: 18px; }
</style>
