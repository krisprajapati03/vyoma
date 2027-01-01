<script setup>
/**
 * "Your order": check the dishes and see the real total (priced by the server).
 * Pay at the end: "Place order". Pay first: choose how to pay, then pay; while a payment is open this page shows what to do next.
 * Whether something is PAID is only ever decided by the server.
 */
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import QRCode from 'qrcode'
import { CreditCard, Smartphone, Store, LoaderCircle, Receipt, ShoppingBag } from '@lucide/vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { lineExtras } from '@shared/api/lineText'
import { rupees } from '../rupees'
import { openRazorpay } from '../razorpay'
import Screen from './Screen.vue'
import StepLine from './StepLine.vue'
import BigNote from './BigNote.vue'
import DishPhoto from './DishPhoto.vue'
import QtyStepper from './QtyStepper.vue'

const props = defineProps({
  token: { type: String, required: true },
  info: { type: Object, required: true },
  lines: { type: Array, required: true },      // the cart
  photos: { type: Object, default: () => ({}) }, // item id -> photo
  checkout: { type: Object, default: null },   // the open payment, from the server
  joined: Boolean,
})
const emit = defineEmits(['close', 'inc', 'dec', 'session', 'placed'])
const toast = useToast()
const post = (p, body) => api(p, { method: 'POST', body: body ?? {}, auth: false })

const payFirst = computed(() => !!props.info.pay_first)
const count = computed(() => props.lines.reduce((n, l) => n + l.qty, 0))
const rough = computed(() => props.lines.reduce((n, l) => n + l.qty * l.price, 0)) // before tax
const items = computed(() => props.lines.map((l) => ({ item_id: l.id, qty: l.qty, ...(l.variantId ? { variant_id: l.variantId } : {}), ...(l.modifierIds.length ? { modifier_ids: l.modifierIds } : {}) })))
const anyPhoto = computed(() => props.lines.some((l) => props.photos[l.id]))
const quote = ref(null)
const noQuote = ref(false)   // the total could not be fetched: show the price before tax instead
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
    noQuote.value = false
    if (!q.methods.includes(method.value)) method.value = q.methods[0]
  } catch (e) {
    if (n !== asked) return
    quote.value = null
    // paying at the end does not need the exact total now; a dish that is sold out is still worth telling
    noQuote.value = !payFirst.value && !(e.status >= 400 && e.status < 500 && e.status !== 429)
    problem.value = noQuote.value ? '' : e.message
  }
}
let wait
watch(items, () => { clearTimeout(wait); asked++; quote.value = null; wait = setTimeout(getQuote, 250) }, { deep: true })
onMounted(() => { if (!props.checkout) getQuote() })

async function place() {
  busy.value = true
  try { emit('placed', await post('/qr/order', { items: items.value })) } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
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
async function change() {
  await act('/qr/checkout/cancel')
  getQuote()
}
</script>

<template>
  <!-- a payment is open -->
  <Screen v-if="checkout" key="pay" title="Finish your payment" :sub="'Table ' + info.table" back @back="emit('close')">
    <StepLine :at="1" pay-first />
    <div class="soft amount"><span>To pay</span><b>{{ rupees(checkout.amount) }}</b></div>

    <template v-if="checkout.method === 'online'">
      <p class="muted">Pay in the secure Razorpay window. Your order goes to the kitchen as soon as the payment is confirmed.</p>
      <p class="wait kard" role="status"><LoaderCircle :size="20" class="spin" /> Waiting for the payment</p>
    </template>
    <template v-else-if="checkout.method === 'upi' && !checkout.claimed">
      <div class="kard scan">
        <div class="upiqr" v-html="upiSvg" />
        <div class="grow"><b>Pay by UPI</b><p class="muted small">Open your app, or scan this from another phone.</p><p class="small id">{{ checkout.upi_id }}</p></div>
      </div>
      <p class="muted">After paying, tap "I have paid". The cashier checks it and sends your order to the kitchen.</p>
    </template>
    <template v-else>
      <p v-if="checkout.method === 'upi'">Thank you. The cashier is checking your payment. This takes a moment.</p>
      <p v-else>Please pay <b>{{ rupees(checkout.amount) }}</b> at the counter and tell them <b>Table {{ info.table }}</b>.</p>
      <p class="wait kard" role="status"><LoaderCircle :size="20" class="spin" /> Waiting for the cashier to confirm</p>
      <p class="muted small">Your order goes to the kitchen by itself after that.</p>
    </template>

    <template v-if="!checkout.claimed" #foot>
      <button v-if="checkout.method === 'online'" class="btn" @click="openOnline(checkout)">Open payment</button>
      <template v-if="checkout.method === 'upi'">
        <a class="btn" :href="upiLink"><Smartphone :size="20" /> Open my UPI app</a>
        <button class="btn btn-soft" :disabled="busy" @click="act('/qr/checkout/claim')">I have paid</button>
      </template>
      <button class="btn btn-outline" :disabled="busy" @click="change">Change order or payment</button>
    </template>
  </Screen>

  <!-- the cart -->
  <Screen v-else key="cart" title="Your order" :sub="`Table ${info.table} · ${count} ${count === 1 ? 'item' : 'items'}`" back @back="emit('close')">
    <template v-if="lines.length">
      <StepLine :at="payFirst ? 0 : 1" :pay-first="payFirst" />
      <div class="kard lines">
        <div v-for="l in lines" :key="l.key" class="cline">
          <DishPhoto v-if="anyPhoto" :src="photos[l.id]" :size="52" />
          <div class="grow"><b>{{ l.name }}</b><p v-if="lineExtras(l)" class="muted small">{{ lineExtras(l) }}</p><p class="muted small">{{ rupees(l.qty * l.price) }}</p></div>
          <QtyStepper :qty="l.qty" :name="l.name" @inc="emit('inc', l)" @dec="emit('dec', l)" />
        </div>
      </div>

      <p v-if="problem" class="problem" role="alert">{{ problem }}</p>
      <div v-else-if="noQuote" class="sums"><div class="line grand"><span class="grow">Total before tax</span><span>{{ rupees(rough) }}</span></div></div>
      <div v-else class="sums" :class="{ dim: !quote }">
        <div class="line muted"><span class="grow">Items</span><span>{{ rupees(quote ? quote.subtotal : rough) }}</span></div>
        <div v-if="quote?.service_charge" class="line muted"><span class="grow">Service charge</span><span>{{ rupees(quote.service_charge) }}</span></div>
        <template v-if="quote?.tax">
          <div v-if="quote.inclusive" class="line muted"><span class="grow">GST {{ quote.gst_rate_bp / 100 }}% (included)</span><span>{{ rupees(quote.tax) }}</span></div>
          <template v-else>
            <div class="line muted"><span class="grow">CGST {{ quote.gst_rate_bp / 200 }}%</span><span>{{ rupees(quote.tax / 2) }}</span></div>
            <div class="line muted"><span class="grow">SGST {{ quote.gst_rate_bp / 200 }}%</span><span>{{ rupees(quote.tax / 2) }}</span></div>
          </template>
        </template>
        <div v-if="quote?.round_off" class="line muted"><span class="grow">Round off</span><span>{{ rupees(quote.round_off) }}</span></div>
        <div class="line grand"><span class="grow">{{ payFirst ? 'To pay' : 'Total' }}</span><span>{{ quote ? rupees(quote.total) : '…' }}</span></div>
      </div>

      <template v-if="payFirst">
        <fieldset v-if="quote" class="ways">
          <legend>How do you want to pay?</legend>
          <label v-for="m in quote.methods" :key="m" class="way" :class="{ on: method === m }">
            <input v-model="method" type="radio" name="way" :value="m" />
            <component :is="ways[m].icon" :size="24" :stroke-width="1.75" />
            <span class="grow"><b>{{ ways[m].title }}</b><small class="muted">{{ ways[m].text }}</small></span>
          </label>
        </fieldset>
        <label v-if="!joined" class="field"><span class="label">Your name (optional)</span><input v-model="guest" class="input" maxlength="40" autocomplete="given-name" placeholder="So the staff know whose order it is" /></label>
      </template>
      <p v-else class="muted small later"><Receipt :size="18" /> You pay at the end, when you ask for the bill.</p>
    </template>
    <BigNote v-else :icon="ShoppingBag" title="Your order is empty" text="Go back to the menu and tap Add on a dish." />

    <template #foot>
      <button v-if="!lines.length" class="btn" @click="emit('close')">Back to the menu</button>
      <button v-else-if="payFirst" class="btn" :disabled="busy || !quote" @click="pay">{{ busy ? 'One moment' : !quote ? 'Pay' : method === 'counter' ? 'Place order, pay at counter' : 'Pay ' + rupees(quote.total) }}</button>
      <button v-else class="btn" :disabled="busy || !!problem" @click="place">{{ busy ? 'One moment' : 'Place order' }}</button>
    </template>
  </Screen>
</template>

<style scoped>
.lines { padding: 4px 16px; }
.cline { display: flex; align-items: center; gap: 12px; padding: 12px 0; border-bottom: 1px solid var(--c-border); }
.cline:last-child { border-bottom: 0; }
.cline b { overflow-wrap: anywhere; }
.sums { padding: 0 2px; }
.dim { opacity: .55; }
.later { display: flex; align-items: center; gap: 8px; }
.later svg { flex-shrink: 0; }
.problem { padding: 14px 16px; border-radius: 16px; background: var(--c-warn); color: var(--c-warn-ink); font-weight: 600; }

.ways { border: 0; margin: 4px 0 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
.ways legend { padding: 0 0 10px; font-weight: 700; }
.way { display: flex; align-items: center; gap: 14px; padding: 12px 16px; border: 1px solid var(--c-border-strong); border-radius: 16px; background: var(--c-surface); cursor: pointer; }
.way input { position: absolute; opacity: 0; }
.way b, .way small { display: block; }
.way small { font-size: 13px; }
.way.on { border-color: var(--c-active); box-shadow: inset 0 0 0 1px var(--c-active); background: color-mix(in srgb, var(--c-tint) 55%, var(--c-surface)); }
.way svg { flex-shrink: 0; color: var(--c-accent-ink); }
#app .way:has(input:focus-visible) { outline: 3px solid var(--c-accent-ink); outline-offset: 2px; }

.amount { display: flex; flex-direction: column; padding: 16px 20px; }
.amount b { font-family: var(--qr-title); font-size: 34px; line-height: 1.15; letter-spacing: -.02em; }
.wait { display: flex; align-items: center; gap: 12px; padding: 16px; font-weight: 600; }
.wait svg { flex-shrink: 0; color: var(--c-accent-ink); }
.spin { animation: spin 1.1s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
.scan { display: flex; align-items: center; gap: 16px; padding: 14px; }
.id { overflow-wrap: anywhere; font-weight: 600; margin-top: 4px; }
</style>
