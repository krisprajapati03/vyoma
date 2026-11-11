<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@shared/api/client'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { label, fmtDate } from '@/lib/format'

const route = useRoute()
const toast = useToast()
const auth = useAuth()
const id = route.params.id

const d = ref(null)
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load() {
  try { d.value = await api(`/crm/invoices/${id}`); error.value = '' } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const inv = computed(() => d.value?.invoice)
const fee = computed(() => (d.value?.lines || []).filter((l) => l.kind === 'fee'))
const tax = computed(() => (d.value?.lines || []).filter((l) => l.kind === 'tax'))

const pay = ref(null)
const openPay = () => { pay.value = { amount: toRupees(d.value.balance), method: 'upi', reference: '', paid_on: '' } }
async function savePay() {
  const f = pay.value
  busy.value = true
  try {
    const body = { amount: toPaise(f.amount), method: f.method, reference: f.reference }
    if (f.paid_on) body.paid_on = f.paid_on
    const res = await api(`/crm/invoices/${id}/payments`, { method: 'POST', body })
    toast.ok(res.fully_paid ? 'Invoice fully paid' : 'Part payment recorded')
    pay.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const voidAsk = ref(false)
async function voidIt() {
  busy.value = true
  try { await api(`/crm/invoices/${id}/void`, { method: 'POST', body: {} }); toast.ok('Invoice voided'); voidAsk.value = false; await load() }
  catch (e) { toast.error(e.message); voidAsk.value = false } finally { busy.value = false }
}
const print = () => window.print()
</script>

<template>
  <div class="page">
    <div class="page-head noprint">
      <router-link to="/invoices" class="btn btn-ghost btn-sm">← Invoices</router-link>
      <span class="spacer" />
      <button class="btn btn-outline" @click="print">Print</button>
      <template v-if="inv && inv.status === 'unpaid'">
        <button v-if="auth.can('invoices.write') && inv.paid === 0" class="btn btn-outline" @click="voidAsk = true">Void</button>
        <button v-if="auth.can('payments.write')" class="btn" @click="openPay">Record payment</button>
      </template>
    </div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>

    <template v-else-if="d">
      <!-- the invoice sheet: black on white paper, also what gets printed -->
      <article class="paper card">
        <header class="ph">
          <div>
            <h2>{{ d.seller.name }}</h2>
            <div v-if="d.seller.address" class="small">{{ d.seller.address }}</div>
            <div v-if="d.seller.gstin" class="small">GSTIN: {{ d.seller.gstin }}</div>
            <div v-if="d.seller.email" class="small">{{ d.seller.email }}</div>
          </div>
          <div class="right">
            <h1>TAX INVOICE</h1>
            <div class="bold">{{ inv.invoice_no }}</div>
            <div class="small">Date: {{ fmtDate(inv.issued_on) }}</div>
            <div class="small">Due: {{ fmtDate(inv.due_on) }}</div>
            <div class="stamp">{{ inv.overdue ? 'OVERDUE' : inv.status.toUpperCase() }}</div>
          </div>
        </header>

        <section class="to">
          <div class="small">Bill to</div>
          <div class="bold">{{ d.bill_to.legal_name || d.bill_to.name }}</div>
          <div v-if="d.bill_to.legal_name && d.bill_to.legal_name !== d.bill_to.name" class="small">{{ d.bill_to.name }}</div>
          <div v-if="d.bill_to.address" class="small">{{ d.bill_to.address }}</div>
          <div v-if="d.bill_to.gstin" class="small">GSTIN: {{ d.bill_to.gstin }}</div>
          <div v-if="d.bill_to.email || d.bill_to.phone" class="small">{{ [d.bill_to.email, d.bill_to.phone].filter(Boolean).join(' · ') }}</div>
        </section>

        <table class="lines">
          <thead><tr><th>Description</th><th class="right">Amount</th></tr></thead>
          <tbody>
            <tr v-for="(l, i) in fee" :key="'f' + i"><td>{{ l.description }}</td><td class="right">{{ formatINR(l.amount) }}</td></tr>
            <tr class="sub"><td>Taxable value</td><td class="right">{{ formatINR(inv.subtotal) }}</td></tr>
            <tr v-for="(l, i) in tax" :key="'t' + i"><td>{{ l.description }}</td><td class="right">{{ formatINR(l.amount) }}</td></tr>
            <tr class="total"><td>Total</td><td class="right">{{ formatINR(inv.total) }}</td></tr>
            <tr v-if="inv.paid > 0"><td>Paid</td><td class="right">{{ formatINR(inv.paid) }}</td></tr>
            <tr v-if="inv.status === 'unpaid'" class="total"><td>Balance due</td><td class="right">{{ formatINR(d.balance) }}</td></tr>
          </tbody>
        </table>

        <section v-if="d.payments.length" class="pays">
          <div class="bold small">Payments received</div>
          <div v-for="p in d.payments" :key="p.id" class="small">{{ fmtDate(p.paid_on) }} · {{ formatINR(p.amount) }} · {{ label(p.method) }}<span v-if="p.reference"> · Ref {{ p.reference }}</span></div>
        </section>
        <footer v-if="d.seller.upi && inv.status === 'unpaid'" class="small">Pay by UPI: {{ d.seller.upi }}</footer>
        <footer class="small foot">This is a computer generated invoice. GST at 18% is charged on the software subscription fee.</footer>
      </article>
    </template>

    <Modal v-if="pay" title="Record payment" @close="pay = null">
      <form id="payform" class="stack" @submit.prevent="savePay">
        <p class="muted">Balance due: <b>{{ formatINR(d.balance) }}</b></p>
        <label class="field"><span class="label">Amount received (Rs)</span><input v-model="pay.amount" class="input" type="number" min="0.01" step="0.01" inputmode="decimal" required /></label>
        <label class="field"><span class="label">Method</span>
          <select v-model="pay.method" class="input"><option value="upi">UPI</option><option value="bank">Bank transfer</option><option value="cash">Cash</option><option value="cheque">Cheque</option></select>
        </label>
        <label class="field"><span class="label">Reference {{ pay.method === 'cash' ? '(optional)' : '(UTR / UPI ref / cheque number)' }}</span><input v-model="pay.reference" class="input" maxlength="100" :required="pay.method !== 'cash'" /></label>
        <label class="field"><span class="label">Payment date (empty = today)</span><input v-model="pay.paid_on" class="input" type="date" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="pay = null">Cancel</button><button class="btn" form="payform" :disabled="busy">Save payment</button></template>
    </Modal>

    <ConfirmModal v-if="voidAsk" title="Void invoice?" message="A voided invoice cannot be paid. You can create a new one instead." confirm-text="Void invoice" :busy="busy" @confirm="voidIt" @close="voidAsk = false" />
  </div>
</template>

<style scoped>
.paper { background: var(--c-paper); color: var(--c-paper-ink); padding: 28px; display: flex; flex-direction: column; gap: 22px; }
.ph { display: flex; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.ph h1 { font-size: 20px; letter-spacing: 1px; }
.stamp { display: inline-block; margin-top: 8px; padding: 2px 10px; border: 2px solid var(--c-paper-ink); font-weight: 800; letter-spacing: 1px; }
.to { padding: 12px 0; border-top: 1px solid var(--c-paper-ink); border-bottom: 1px solid var(--c-paper-ink); }
.lines { width: 100%; border-collapse: collapse; }
.lines th { text-align: left; padding: 8px 0; border-bottom: 2px solid var(--c-paper-ink); }
.lines th.right { text-align: right; }
.lines td { padding: 8px 0; border-bottom: 1px solid var(--c-border-strong); }
.lines tr.sub td, .lines tr.total td { font-weight: 700; }
.lines tr.total td { border-top: 2px solid var(--c-paper-ink); font-size: 16px; }
.pays { display: flex; flex-direction: column; gap: 2px; }
.foot { opacity: .7; }

@media print {
  .noprint { display: none !important; }
  .paper { border: 0; box-shadow: none; padding: 0; }
}
@media (max-width: 640px) { .paper { padding: 16px; } }
</style>

<style>
@media print {
  .top, .side, .scrim, .offline { display: none !important; }
  .shell, .body, .main { display: block !important; height: auto !important; overflow: visible !important; }
  body, .card { background: var(--c-paper) !important; }
}
</style>
