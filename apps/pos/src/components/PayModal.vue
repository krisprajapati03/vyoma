<script setup>
/**
 * Cashier: bill -> discount -> take payment (cash / UPI / card, split allowed) -> receipt.
 * The server builds the bill and checks the payment; this screen only collects it.
 */
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useShift } from '@/stores/shift'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise } from '@shared/api/money'
import { lineQty } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { getPrintSettings, printBill } from '@shared/print/agent'
import Modal from '@shared/ui/Modal.vue'
import UpiQr from '@shared/ui/UpiQr.vue'
import BillPreview80mm from '@shared/ui/BillPreview80mm.vue'
import Icon from '@/components/Icon.vue'

const props = defineProps({ orderId: { type: String, required: true } })
// settled: money taken (refresh the floor now). paid: the cashier closed the receipt (leave the screen).
const emit = defineEmits(['close', 'paid', 'settled'])

const auth = useAuth()
const shift = useShift()
const toast = useToast()

const detail = ref(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const discKind = ref('percent')
const discInput = ref('')
const parts = ref([])        // { method, amount (rupees text), reference }
const receipt = ref(null)
const tendered = ref('')     // cash handed over, only to show the change

// ---- loyalty customer (module "loyalty"): attach by mobile number, redeem points as a discount
const canLoyalty = computed(() => auth.can('customer.manage'))
const rules = ref(null)          // { enabled, point_value, min_redeem, max_redeem_bp, earn_per_100 }
const phone = ref('')
const custName = ref('')
const redeem = ref('')           // points to use
const custBusy = ref(false)
const member = computed(() => (detail.value?.customer?.is_member ? detail.value.customer : null))
const redeemValue = computed(() => (rules.value ? Math.max(0, Math.round(Number(redeem.value) || 0)) * rules.value.point_value : 0))
const limitBP = computed(() => detail.value?.discount_limit_bp ?? 10000)

async function loadRules() {
  if (!canLoyalty.value) return
  try { rules.value = await api('/loyalty/settings') } catch { rules.value = null }
}
async function attach() {
  custBusy.value = true
  error.value = ''
  try {
    await api(`/orders/${props.orderId}/customer`, { method: 'POST', body: { phone: phone.value, name: custName.value } })
    phone.value = ''; custName.value = ''
    await generate()
  } catch (e) { error.value = e.message } finally { custBusy.value = false }
}
async function detach() {
  custBusy.value = true
  try {
    await api(`/orders/${props.orderId}/customer`, { method: 'DELETE' })
    redeem.value = ''
    await generate()
  } catch (e) { error.value = e.message } finally { custBusy.value = false }
}
const useAll = () => {
  const r = rules.value
  if (!r || !member.value || !bill.value) return
  const base = bill.value.subtotal - bill.value.discount_amount + bill.value.loyalty_amount
  const most = Math.floor((base * r.max_redeem_bp) / 10000 / r.point_value)
  redeem.value = String(Math.max(0, Math.min(member.value.points + bill.value.loyalty_points, most)))
}

const bill = computed(() => detail.value?.bill)
const total = computed(() => bill.value?.grand_total || 0)
const entered = computed(() => parts.value.reduce((n, p) => n + toPaise(p.amount || 0), 0))
const remaining = computed(() => total.value - entered.value)
const canDiscount = computed(() => auth.can('discount.apply'))
const upiPart = computed(() => parts.value.find((p) => p.method === 'upi' && toPaise(p.amount || 0) > 0))
const cashPart = computed(() => parts.value.find((p) => p.method === 'cash'))
const change = computed(() => {
  if (tendered.value === '' || !cashPart.value) return null
  return toPaise(tendered.value) - toPaise(cashPart.value.amount || 0)
})

async function generate() {
  error.value = ''
  try {
    const body = {}
    const n = Number(discInput.value)
    if (canDiscount.value && n > 0) {
      body.discount_type = discKind.value
      body.discount_value = discKind.value === 'percent' ? Math.min(Math.round(n * 100), 10000) : toPaise(n)
    }
    const pts = Math.round(Number(redeem.value) || 0)
    if (pts > 0 && canLoyalty.value) body.redeem_points = pts
    detail.value = await api(`/orders/${props.orderId}/bill`, { method: 'POST', body })
    // keep one full-payment row in sync with the (possibly changed) total
    if (parts.value.length <= 1) quick(parts.value[0]?.method || 'cash')
    if (detail.value.bill.loyalty_points) redeem.value = String(detail.value.bill.loyalty_points)
  } catch (e) { error.value = e.message }
}

onMounted(async () => {
  try { if (!shift.loaded) await shift.load() } catch { /* the server will refuse if there is no shift */ }
  await Promise.all([generate(), loadRules()])
  loading.value = false
})

const rupees = (p) => (p / 100).toFixed(2)
function quick(method) { parts.value = [{ method, amount: rupees(total.value), reference: '' }]; tendered.value = '' }
function addPart() {
  parts.value.push({ method: parts.value.some((p) => p.method === 'cash') ? 'upi' : 'cash', amount: remaining.value > 0 ? rupees(remaining.value) : '', reference: '' })
}
const removePart = (i) => parts.value.splice(i, 1)

async function pay() {
  busy.value = true
  error.value = ''
  try {
    const res = await api(`/bills/${bill.value.id}/pay`, {
      method: 'POST',
      body: {
        expected_total: total.value,
        payments: parts.value.filter((p) => toPaise(p.amount || 0) > 0).map((p) => ({ method: p.method, amount: toPaise(p.amount), reference: p.reference })),
      },
    })
    receipt.value = res
    toast.ok('Payment received')
    if (getPrintSettings().enabled && getPrintSettings().autoPrintBill) {
      printBill(res).then((r) => { if (!r.ok) toast.error('Receipt did not print: ' + r.error) })
    }
    emit('settled')
  } catch (e) {
    error.value = e.message
    if (/shift/i.test(e.message)) shift.load()
  } finally { busy.value = false }
}
</script>

<template>
  <BillPreview80mm v-if="receipt" :detail="receipt" @close="emit('paid')" />

  <Modal v-else title="Bill and payment" wide @close="emit('close')">
    <p v-if="loading" class="empty">Preparing the bill</p>
    <p v-else-if="!detail" class="error-text">{{ error }}</p>

    <div v-else class="grid">
      <section class="stack">
        <div class="row"><strong class="grow">{{ detail.label }}</strong><span class="badge">{{ bill.invoice_no }}</span></div>
        <div class="lines">
          <div v-for="l in detail.lines" :key="l.id" class="row small"><span class="grow">{{ lineQty(l) }} {{ l.name }}<span v-if="lineExtras(l)" class="muted"> · {{ lineExtras(l) }}</span></span><span>{{ formatINR(l.unit_price * l.qty) }}</span></div>
        </div>

        <div v-if="canDiscount" class="row">
          <select class="input kind" v-model="discKind"><option value="percent">%</option><option value="flat">₹</option></select>
          <input class="input" type="number" min="0" inputmode="decimal" v-model="discInput" placeholder="Discount" />
          <button class="btn btn-outline" @click="generate">Apply</button>
        </div>
        <p v-if="canDiscount && limitBP < 10000" class="hint">You can give up to {{ limitBP / 100 }}% discount.</p>

        <div v-if="canLoyalty" class="cust stack">
          <template v-if="member">
            <div class="row">
              <div class="grow"><b>{{ member.name || member.phone }}</b><div class="small muted">{{ member.phone }} · {{ member.points + bill.loyalty_points }} points</div></div>
              <button class="btn btn-ghost btn-sm" :disabled="custBusy" @click="detach">Remove</button>
            </div>
            <div v-if="rules?.enabled" class="row">
              <input class="input" type="number" min="0" step="1" inputmode="numeric" v-model="redeem" placeholder="Points to use" aria-label="Points to use" />
              <button class="btn btn-ghost btn-sm" @click="useAll">Max</button>
              <button class="btn btn-outline" @click="generate">Apply</button>
            </div>
            <p v-if="rules?.enabled" class="hint">1 point = {{ formatINR(rules.point_value) }}{{ redeem ? ' · ' + formatINR(redeemValue) + ' off' : '' }}. Least {{ rules.min_redeem }} points, up to {{ rules.max_redeem_bp / 100 }}% of the bill.</p>
          </template>
          <template v-else>
            <div class="row">
              <input class="input" type="tel" inputmode="numeric" maxlength="14" v-model="phone" placeholder="Customer mobile number" aria-label="Customer mobile number" />
              <input class="input" v-model="custName" maxlength="60" placeholder="Name (optional)" aria-label="Customer name" />
              <button class="btn btn-outline" :disabled="custBusy || phone.replace(/\D/g, '').length < 10" @click="attach">Add</button>
            </div>
            <p class="hint">Add the customer to give loyalty points and to send the bill on WhatsApp</p>
          </template>
        </div>

        <div class="totals">
          <div class="tr"><span>Subtotal</span><span>{{ formatINR(bill.subtotal) }}</span></div>
          <div v-if="bill.discount_amount" class="tr"><span>Discount</span><span>-{{ formatINR(bill.discount_amount) }}</span></div>
          <div v-if="bill.loyalty_amount" class="tr"><span>Loyalty points ({{ bill.loyalty_points }})</span><span>-{{ formatINR(bill.loyalty_amount) }}</span></div>
          <div v-if="bill.service_charge" class="tr"><span>Service charge</span><span>{{ formatINR(bill.service_charge) }}</span></div>
          <template v-if="bill.document_type === 'tax_invoice'">
            <div class="tr muted"><span>CGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ formatINR(bill.cgst) }}</span></div>
            <div class="tr muted"><span>SGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ formatINR(bill.sgst) }}</span></div>
          </template>
          <div v-if="bill.round_off" class="tr muted"><span>Round off</span><span>{{ formatINR(bill.round_off) }}</span></div>
          <div class="tr grand"><span>To pay</span><span>{{ formatINR(total) }}</span></div>
        </div>
      </section>

      <section class="stack">
        <div v-if="!shift.isOpen" class="card pad warn"><b>Your cash shift is closed.</b> Open it first (top bar), then take payment.</div>

        <div class="row wrap">
          <button class="btn btn-outline btn-sm" @click="quick('cash')">Cash</button>
          <button class="btn btn-outline btn-sm" @click="quick('upi')">UPI</button>
          <button class="btn btn-outline btn-sm" @click="quick('card')">Card</button>
          <button class="btn btn-ghost btn-sm" @click="addPart">+ Split</button>
        </div>

        <div v-for="(p, i) in parts" :key="i" class="part">
          <select class="input m" v-model="p.method"><option value="cash">Cash</option><option value="upi">UPI</option><option value="card">Card</option><option value="other">Other</option></select>
          <input class="input" type="number" min="0" step="0.01" inputmode="decimal" v-model="p.amount" aria-label="Amount" />
          <button v-if="parts.length > 1" class="btn btn-ghost btn-sm" aria-label="Remove" @click="removePart(i)"><Icon name="x" /></button>
          <input v-if="p.method !== 'cash'" class="input ref" v-model="p.reference" placeholder="Reference / last 4 digits (optional)" maxlength="60" />
        </div>

        <div v-if="cashPart" class="row">
          <label class="field grow"><span class="label small">Cash received (to show change)</span>
            <input class="input" type="number" min="0" step="0.01" inputmode="decimal" v-model="tendered" />
          </label>
          <div v-if="change != null" class="bold change">{{ change >= 0 ? 'Return ' + formatINR(change) : 'Short ' + formatINR(-change) }}</div>
        </div>

        <div v-if="upiPart && detail.outlet.upi_id" class="row upi">
          <UpiQr :upi-id="detail.outlet.upi_id" :name="detail.outlet.name" :amount="toPaise(upiPart.amount)" :note="'Bill ' + bill.invoice_no" :size="132" />
          <div class="small muted">Customer scans and pays {{ formatINR(toPaise(upiPart.amount)) }}.<br />Confirm in your UPI app, then press Receive payment.</div>
        </div>
        <p v-else-if="upiPart" class="hint">Add the restaurant UPI ID in Admin, Outlet &amp; GST to show a payment QR here</p>

        <div class="tr" :class="{ bold: remaining !== 0 }"><span>{{ remaining === 0 ? 'Payment matches the bill' : remaining > 0 ? 'Still to collect' : 'Too much entered' }}</span><span><Icon v-if="remaining === 0" name="check" /><template v-else>{{ formatINR(Math.abs(remaining)) }}</template></span></div>
        <p v-if="error" class="error-text">{{ error.charAt(0).toUpperCase() + error.slice(1) }}</p>
      </section>
    </div>

    <template v-if="detail" #footer>
      <button class="btn btn-outline" @click="emit('close')">Close</button>
      <button class="btn" :disabled="busy || remaining !== 0 || !parts.length || !shift.isOpen" @click="pay">Receive payment</button>
    </template>
  </Modal>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: 1fr 1fr; gap: 20px; }
.lines { max-height: 160px; overflow: auto; border: 1px solid var(--c-border); border-radius: 10px; padding: 8px 12px; display: flex; flex-direction: column; gap: 4px; }
.kind { width: 80px; flex: none; }
.cust { border: 1px solid var(--c-border); border-radius: 10px; padding: 12px; }
.cust .row { flex-wrap: wrap; }
.cust .input { flex: 1 1 110px; }
.totals { display: flex; flex-direction: column; gap: 4px; border-top: 1px solid var(--c-border); padding-top: 8px; }
.tr { display: flex; justify-content: space-between; gap: 12px; }
.tr.grand { font-size: 20px; font-weight: 600; padding-top: 8px; }
.part { display: grid; grid-template-columns: 110px 1fr auto; gap: 8px; align-items: center; }
.part .ref { grid-column: 1 / -1; }
.warn { border: 2px solid var(--c-text); }
.change { white-space: nowrap; }
.upi { align-items: flex-start; }
@media (max-width: 720px) { .grid { grid-template-columns: 1fr; } }
</style>
