<script setup>
/**
 * Pay-first cart: check the dishes, see the real total (priced by the server), choose how to pay, pay.
 * While a payment is open it shows what to do next. Whether it is PAID is only ever decided by the server.
 */
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import QRCode from 'qrcode'
import { Minus, Plus, CreditCard, Smartphone, Store, LoaderCircle } from '@lucide/vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'
import { lineExtras } from '@shared/api/lineText'
import Modal from '@shared/ui/Modal.vue'
import { openRazorpay } from '../razorpay'

const props = defineProps({
  token: { type: String, required: true },
  info: { type: Object, required: true },
  lines: { type: Array, required: true },      // the cart
  checkout: { type: Object, default: null },   // the open payment, from the server
  joined: Boolean,
})
const emit = defineEmits(['close', 'inc', 'dec', 'session'])
const toast = useToast()
const post = (p, body) => api(p, { method: 'POST', body: body ?? {}, auth: false })

const items = computed(() => props.lines.map((l) => ({ item_id: l.id, qty: l.qty, ...(l.variantId ? { variant_id: l.variantId } : {}), ...(l.modifierIds.length ? { modifier_ids: l.modifierIds } : {}) })))
const quote = ref(null)
const problem = ref('')
const method = ref('')
const guest = ref('')
const busy = ref(false)

const ways = {
  online: { icon: CreditCard, title: 'Pay online', text: 'UPI, card or net banking' },
  upi: { icon: Smartphone, title: 'Pay with a UPI app', text: 'The cashier confirms it, then cooking starts' },
  counter: { icon: Store, title: 'Pay at the counter', text: 'Cooking starts after you have paid there' },
}

let asked = 0
async function getQuote() {
  if (!items.value.length) { quote.value = null; return }
  const n = ++asked
  try {
    const q = await post(`/qr/t/${props.token}/quote`, { items: items.value })
    if (n !== asked) return
    quote.value = q
    problem.value = ''
    if (!q.methods.includes(method.value)) method.value = q.methods[0]
  } catch (e) { if (n === asked) { quote.value = null; problem.value = e.message } }
}
let wait
watch(items, () => { quote.value = null; clearTimeout(wait); wait = setTimeout(getQuote, 250) }, { deep: true })
onMounted(() => { if (!props.checkout) getQuote() })

async function pay() {
  busy.value = true
  try {
    if (!props.joined) await post(`/qr/t/${props.token}/join`, { guest_name: guest.value })
    const s = await post('/qr/checkout', { items: items.value, method: method.value, total: quote.value.total })
    emit('session', s)
    if (s.checkout?.method === 'online') openOnline(s.checkout)
  } catch (e) {
    toast.error(e.message)
    if (e.status === 409) getQuote()
  } finally { busy.value = false }
}

// ---- online: Razorpay's own window; afterwards OUR server asks Razorpay whether it is paid ----
const checking = ref(false)
async function check(silent) {
  if (checking.value) return
  checking.value = true
  try { emit('session', await post('/qr/checkout/check')) } catch (e) { if (!silent) toast.error(e.message) } finally { checking.value = false }
}
async function openOnline(c) {
  try { await openRazorpay({ checkout: c, info: props.info, onPaid: () => check(false), onClose: () => check(true) }) }
  catch (e) { toast.error(e.message) }
}
const poll = setInterval(() => { if (props.checkout?.method === 'online' && document.visibilityState === 'visible') check(true) }, 5000)
onBeforeUnmount(() => { clearInterval(poll); clearTimeout(wait) })

// ---- UPI id: the guest pays in any UPI app, the cashier confirms ----
const upiLink = computed(() => {
  const c = props.checkout
  if (c?.method !== 'upi') return ''
  return `upi://pay?pa=${encodeURIComponent(c.upi_id)}&pn=${encodeURIComponent(props.info.outlet)}&am=${(c.amount / 100).toFixed(2)}&tn=${encodeURIComponent(`Table ${props.info.table} order ${c.ref}`)}&cu=INR`
})
const upiSvg = ref('')
watch(upiLink, async (l) => { upiSvg.value = l ? await QRCode.toString(l, { type: 'svg', margin: 0 }) : '' }, { immediate: true })

async function act(path) {
  busy.value = true
  try { emit('session', await post(path)) } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function back() {
  await act('/qr/checkout/cancel')
  getQuote()
}
</script>

<template>
  <!-- a payment is open -->
  <Modal v-if="checkout" title="Finish your payment" @close="emit('close')">
    <div class="open">
      <div class="amount">{{ formatINR(checkout.amount) }}</div>

      <template v-if="checkout.method === 'online'">
        <p class="muted">Pay in the secure Razorpay window. Your order goes to the kitchen as soon as the payment is confirmed.</p>
        <button class="btn btn-lg btn-block" @click="openOnline(checkout)">Open payment</button>
        <p class="wait" role="status"><LoaderCircle :size="18" class="spin" /> Waiting for the payment</p>
      </template>

      <template v-else-if="checkout.method === 'upi' && !checkout.claimed">
        <a class="btn btn-lg btn-block" :href="upiLink">Open my UPI app</a>
        <div class="scan">
          <div class="qr" v-html="upiSvg" />
          <p class="muted">Or scan this from another phone.<br />UPI ID: <b>{{ checkout.upi_id }}</b></p>
        </div>
        <button class="btn btn-outline btn-lg btn-block" :disabled="busy" @click="act('/qr/checkout/claim')">I have paid</button>
        <p class="muted small">Tap this after paying. The cashier checks it and sends your order to the kitchen.</p>
      </template>

      <template v-else>
        <p v-if="checkout.method === 'upi'">Thank you. The cashier is checking your payment. This takes a moment.</p>
        <p v-else>Please pay <b>{{ formatINR(checkout.amount) }}</b> at the counter and tell them <b>Table {{ info.table }}</b>.</p>
        <p class="wait" role="status"><LoaderCircle :size="18" class="spin" /> Waiting for the cashier to confirm</p>
        <p class="muted small">Your order goes to the kitchen by itself after that.</p>
      </template>
    </div>
    <template v-if="!checkout.claimed" #footer><button class="btn btn-secondary" :disabled="busy" @click="back">Change order or payment</button></template>
  </Modal>

  <!-- the cart -->
  <Modal v-else title="Your order" @close="emit('close')">
    <div v-if="lines.length">
      <div v-for="l in lines" :key="l.key" class="cline">
        <div class="grow"><b>{{ l.name }}</b><p v-if="lineExtras(l)" class="muted small">{{ lineExtras(l) }}</p><p>{{ formatINR(l.qty * l.price) }}</p></div>
        <div class="mini"><button :aria-label="'Remove one ' + l.name" @click="emit('dec', l)"><Minus :size="16" /></button><b>{{ l.qty }}</b><button :aria-label="'Add one more ' + l.name" @click="emit('inc', l)"><Plus :size="16" /></button></div>
      </div>

      <p v-if="problem" class="problem" role="alert">{{ problem }}</p>
      <div v-else class="sums" :class="{ dim: !quote }">
        <div class="line muted"><span class="grow">Items</span><span>{{ quote ? formatINR(quote.subtotal) : '…' }}</span></div>
        <div v-if="quote?.service_charge" class="line muted"><span class="grow">Service charge</span><span>{{ formatINR(quote.service_charge) }}</span></div>
        <div v-if="quote?.tax" class="line muted"><span class="grow">GST {{ quote.gst_rate_bp / 100 }}%{{ quote.inclusive ? ' (included)' : '' }}</span><span>{{ formatINR(quote.tax) }}</span></div>
        <div v-if="quote?.round_off" class="line muted"><span class="grow">Round off</span><span>{{ formatINR(quote.round_off) }}</span></div>
        <div class="line grand"><span class="grow">To pay</span><span>{{ quote ? formatINR(quote.total) : '…' }}</span></div>
      </div>

      <fieldset v-if="quote" class="ways">
        <legend>How do you want to pay?</legend>
        <label v-for="m in quote.methods" :key="m" class="way" :class="{ on: method === m }">
          <input type="radio" name="way" :value="m" v-model="method" />
          <component :is="ways[m].icon" :size="22" :stroke-width="1.75" />
          <span class="grow"><b>{{ ways[m].title }}</b><small class="muted">{{ ways[m].text }}</small></span>
        </label>
      </fieldset>
      <label v-if="!joined" class="field"><span class="label">Your name (optional)</span><input class="input" v-model="guest" maxlength="40" placeholder="So the staff know whose order it is" /></label>
    </div>
    <div v-else class="empty-cart"><h2>Your order is empty</h2><p class="muted">Go back to the menu and tap + on a dish.</p></div>
    <template #footer>
      <button class="btn btn-lg btn-block" :disabled="busy || !lines.length || !quote" @click="pay">{{ busy ? 'One moment' : !quote ? 'Pay' : method === 'counter' ? 'Place order, pay at counter' : 'Pay ' + formatINR(quote.total) }}</button>
    </template>
  </Modal>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.small { font-size: 13px; }
.cline { display: flex; align-items: center; gap: 16px; padding: 12px 0; border-bottom: 1px solid var(--c-border); }
.cline b { font-weight: 600; }
.mini { display: flex; align-items: center; border: 1px solid var(--c-border-strong); border-radius: 12px; }
.mini button { width: 40px; height: 40px; border: 0; background: transparent; display: grid; place-items: center; cursor: pointer; }
.mini b { min-width: 20px; text-align: center; }
.sums { display: flex; flex-direction: column; gap: 6px; padding-top: 14px; }
.sums.dim { opacity: .5; }
.line { display: flex; gap: 12px; align-items: baseline; }
.line.grand { padding-top: 6px; font-size: 20px; font-weight: 700; }
.problem { margin-top: 14px; padding: 12px 14px; border-radius: 12px; background: var(--qr-rail); font-weight: 500; }

.ways { border: 0; margin: 20px 0 16px; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.ways legend { padding: 0 0 10px; font-weight: 600; }
.way { display: flex; align-items: center; gap: 12px; padding: 12px 14px; border: 1px solid var(--c-border-strong); border-radius: 14px; cursor: pointer; }
.way input { position: absolute; opacity: 0; }
.way small { display: block; font-size: 13px; }
.way.on { border-color: var(--c-primary); background: var(--qr-tint); box-shadow: inset 0 0 0 1px var(--c-primary); }
.way.on svg { color: var(--c-accent-ink); }
.way:has(input:focus-visible) { outline: 2px solid var(--c-accent-ink); outline-offset: 2px; }

.open { display: flex; flex-direction: column; gap: 14px; }
.amount { font-size: 34px; font-weight: 700; letter-spacing: -1px; line-height: 1.1; }
.wait { display: flex; align-items: center; gap: 10px; padding: 14px 16px; border-radius: 14px; background: var(--qr-tint); font-weight: 600; }
.wait svg { flex-shrink: 0; color: var(--c-accent-ink); }
.spin { animation: spin 1.1s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
.scan { display: flex; align-items: center; gap: 16px; }
.scan p { font-size: 14px; overflow-wrap: anywhere; }
.qr { width: 120px; height: 120px; flex-shrink: 0; padding: 8px; background: var(--c-paper); color: var(--c-paper-ink); border-radius: 12px; box-sizing: content-box; }
.qr :deep(svg) { width: 100%; height: 100%; display: block; }
.empty-cart { padding: 40px 16px; text-align: center; }
</style>
