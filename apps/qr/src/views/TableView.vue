<script setup>
/**
 * The guest's phone, "side rail" layout: categories on the left, dishes on the right.
 * Pay first (normal): scan -> pick dishes -> pay -> the order goes to the kitchen -> notification when it is ready.
 * Pay later (Admin setting): scan -> staff approve -> order -> watch status -> bill -> pay.
 * Security lives on the server: the table always comes from this phone's own session, never from this page.
 */
import { ref, computed, watch, nextTick, onMounted, onBeforeUnmount } from 'vue'
import { useRoute } from 'vue-router'
import QRCode from 'qrcode'
import { Search, X, Plus, Minus, Users, Receipt, Check, CreditCard, HandPlatter, BellRing, ChevronRight, CircleHelp, Sun, Moon } from '@lucide/vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { beep } from '@shared/api/stream'
import { setTheme, applyAccent } from '@shared/theme/palette.js'
import Modal from '@shared/ui/Modal.vue'
import ItemOptions from '@shared/ui/ItemOptions.vue'
import MenuItemCard from '../components/MenuItemCard.vue'
import OrderTracker from '../components/OrderTracker.vue'
import PaySheet from '../components/PaySheet.vue'
import NotifyCard from '../components/NotifyCard.vue'

const route = useRoute()
const toast = useToast()
const token = route.params.token

const info = ref(null)
const invalid = ref('')
const sess = ref(null)
const cat = ref('')              // the category in view (highlighted in the rail)
const search = ref('')
const vegOnly = ref(false)
const lines = ref([])
const cartOpen = ref(false)
const helpOpen = ref(false)
const statusOpen = ref(false)    // "Your orders" sheet
const searchOpen = ref(false)
const readyNo = ref(0)           // order number that has just become ready
const paidNo = ref(0)            // order number that has just been paid
const busy = ref(false)
const showJoin = ref(null)       // 'new' | 'pin'
const guest = ref('')
const pin = ref('')
const upiSvg = ref('')
const wasActive = ref(false)
const dark = ref(document.documentElement.dataset.theme === 'dark')

const get = (p) => api(p, { auth: false })
const post = (p, body) => api(p, { method: 'POST', body: body ?? {}, auth: false })

async function loadInfo() {
  try {
    info.value = await get(`/qr/t/${token}`)
    applyAccent(info.value.accent) // the colour the restaurant picked in Admin
    try { localStorage.setItem('qr_accent', info.value.accent) } catch { /* private mode */ }
  } catch (e) { if (!info.value || e.status === 404) invalid.value = e.message } // a short network drop keeps the menu on screen
}
async function loadSession() {
  try { setSession(await get('/qr/session')) } catch { /* try again on the next poll */ }
}
function setSession(s) {
  const before = sess.value
  sess.value = s
  if (s.state === 'active' && s.device === 'active') wasActive.value = true
  // the kitchen pressed "Ready": ring here too (the phone notification comes from the server)
  for (const o of s.orders || []) {
    const old = before?.orders?.find((x) => x.no === o.no)
    if (o.status === 'ready' && old && old.status !== 'ready') { readyNo.value = o.no; beep(); navigator.vibrate?.([200, 100, 200]) }
  }
  followPayment(s)
}

// ---- pay first: remember which payment is open, also when the phone reloads the page after the UPI app ----
const payFirst = computed(() => !!info.value?.pay_first)
const store = 'qr_cart_' + token
const saved = (() => { try { return JSON.parse(sessionStorage.getItem(store)) || {} } catch { return {} } })()
if (Array.isArray(saved.lines)) lines.value = saved.lines
const open = ref(saved.open || null) // { ref, last } = open payment, and the newest order number before it
watch([lines, open], () => { try { sessionStorage.setItem(store, JSON.stringify({ lines: lines.value, open: open.value })) } catch { /* private mode */ } }, { deep: true })
function followPayment(s) {
  if (!s.pay_first) return
  const newest = s.orders?.[0]?.no || 0
  if (open.value && open.value.ref !== s.checkout?.ref) {
    if (newest !== open.value.last) { // paid: the order exists now
      lines.value = []
      cartOpen.value = false
      paidNo.value = newest
    } else if (s.declined === open.value.ref) toast.error('The cashier could not find your payment. Please ask at the counter.')
    open.value = null
  }
  if (s.checkout) open.value = { ref: s.checkout.ref, last: open.value ? open.value.last : newest }
}

let timer, menuTimer
const visible = () => document.visibilityState === 'visible' && !invalid.value
const wake = () => { if (visible()) { loadSession(); loadInfo() } }
onMounted(async () => {
  await loadInfo()
  await loadSession()
  timer = setInterval(() => { if (visible()) loadSession() }, 4000)
  menuTimer = setInterval(() => { if (visible()) loadInfo() }, 45000) // new colour, prices, sold-out dishes
  document.addEventListener('visibilitychange', wake)
  addEventListener('scroll', spy, { passive: true })
})
onBeforeUnmount(() => { clearInterval(timer); clearInterval(menuTimer); document.removeEventListener('visibilitychange', wake); removeEventListener('scroll', spy) })

const toggleTheme = () => { dark.value = !dark.value; setTheme(dark.value ? 'dark' : 'light') }

const ordering = computed(() => sess.value?.state === 'active' && sess.value?.device === 'active')
const waiting = computed(() => (sess.value && sess.value.state === 'pending') || sess.value?.device === 'pending')
const canPick = computed(() => !!info.value?.ordering_enabled && (payFirst.value || ordering.value))
const ended = computed(() => !payFirst.value && wasActive.value && sess.value?.state === 'none')
const bill = computed(() => sess.value?.bill)
const live = computed(() => (sess.value?.orders || []).filter((o) => o.status !== 'served'))
const stateText = { pending_approval: 'is waiting for the staff', new: 'sent to the kitchen', preparing: 'is being cooked', ready: 'is ready' }
// the one line above the menu that says what is happening / what to do next
const strip = computed(() => {
  if (!info.value?.ordering_enabled) return { icon: CircleHelp, title: 'Please order with your waiter', text: 'Ordering from your phone is not available here.' }
  if (sess.value?.checkout) return { icon: CreditCard, title: 'Finish your payment', text: formatINR(sess.value.checkout.amount) + (sess.value.checkout.claimed ? ', the cashier is checking it' : ' to pay'), go: () => { cartOpen.value = true } }
  if (ordering.value && bill.value) return { icon: Receipt, title: 'Your bill is ready', text: formatINR(bill.value.total) + ' to pay', go: () => { statusOpen.value = true } }
  if (live.value.length) return { icon: live.value.some((o) => o.status === 'ready') ? BellRing : HandPlatter, title: `Order #${live.value[0].no} ${stateText[live.value[0].status] || live.value[0].status}`, text: live.value.length > 1 ? `and ${live.value.length - 1} more. Tap to see` : 'Tap to follow it', go: () => { statusOpen.value = true } }
  if (sess.value?.orders?.length) return { icon: Check, title: 'Your orders', text: 'Served. Enjoy your meal', go: () => { statusOpen.value = true } }
  if (payFirst.value) return null
  if (waiting.value) return { icon: Users, title: 'Waiting for the staff to approve your table', text: 'You can browse the menu meanwhile.' }
  if (ordering.value) return { icon: Check, title: 'Your table is ready', text: 'Tap + on any dish, then place your order.', go: sess.value.table_pin ? () => { statusOpen.value = true } : null }
  return { icon: HandPlatter, title: 'Start ordering', text: 'A waiter confirms your table first.', go: () => { showJoin.value = 'new' } }
})

// ---- menu: one section per category; the rail follows the scrolling ----
const allItems = computed(() => info.value?.items || [])
const searching = computed(() => search.value.trim().length > 0)
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return allItems.value.filter((i) => (!vegOnly.value || i.food_type === 'veg') && (!q || i.name.toLowerCase().includes(q) || (i.description || '').toLowerCase().includes(q)))
})
const cats = computed(() => (info.value?.categories || []).map((c) => {
  const all = allItems.value.filter((i) => i.category_id === c.id)
  return { ...c, image: all.find((i) => i.image)?.image || '', items: filtered.value.filter((i) => i.category_id === c.id) }
}))
const sections = computed(() => (searching.value ? [{ id: 'x', name: '', items: filtered.value }] : cats.value.filter((c) => c.items.length)))

const top = ref(null) // the sticky top bar
let still = 0         // while a tap scrolls the page, the rail does not follow
function spy() {
  if (searching.value || Date.now() < still) return
  const line = (top.value?.offsetHeight || 0) + 60
  let now = sections.value[0]?.id || ''
  for (const s of sections.value) { const el = document.getElementById('cat-' + s.id); if (el && el.getBoundingClientRect().top <= line) now = s.id }
  if (innerHeight + scrollY >= document.documentElement.scrollHeight - 4 && scrollY > 0) now = sections.value.at(-1)?.id || now
  if (now !== cat.value) { cat.value = now; document.getElementById('rail-' + now)?.scrollIntoView({ block: 'nearest', inline: 'nearest' }) }
}
watch(sections, () => nextTick(spy))
async function goTo(c) {
  search.value = ''; searchOpen.value = false
  if (!c.items.length) vegOnly.value = false
  await nextTick()
  cat.value = c.id
  still = Date.now() + 700
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches
  document.getElementById('cat-' + c.id)?.scrollIntoView({ behavior: calm ? 'auto' : 'smooth', block: 'start' })
}
const searchBox = ref(null)
function toggleSearch() {
  searchOpen.value = !searchOpen.value
  if (searchOpen.value) nextTick(() => searchBox.value?.focus())
  else search.value = ''
}
// The CRM team decides per restaurant whether guests see veg / non-veg marks (off for a pure-veg restaurant)
const mixedMenu = computed(() => info.value?.show_food_type !== false)
const hasVeg = computed(() => mixedMenu.value && allItems.value.some((i) => i.food_type === 'veg') && allItems.value.some((i) => i.food_type !== 'veg' && i.food_type !== 'none'))
// when any dish has a photo, dishes without one get an empty frame so the rows stay lined up
const hasPhotos = computed(() => allItems.value.some((i) => i.image))

// ---- cart ----
const qty = (id) => lines.value.filter((l) => l.id === id).reduce((n, l) => n + l.qty, 0)
const count = computed(() => lines.value.reduce((n, l) => n + l.qty, 0))
const total = computed(() => lines.value.reduce((n, l) => n + l.qty * l.price, 0))

// A line is an item with one size and one set of add-ons: the same dish in another size is another line.
const hasOpts = (i) => !!(i.variants?.length || i.group_ids?.length)
const keyOf = (id, o = {}) => id + '|' + (o.variantId || '') + '|' + [...(o.modifierIds || [])].sort().join(',')
const optionsFor = ref(null)
const zoom = ref(null)   // item whose photo is shown big
function add(i, o = {}) {
  const key = keyOf(i.id, o)
  const l = lines.value.find((x) => x.key === key)
  if (l) { if (l.qty < 10) l.qty++ }
  else lines.value.push({ key, id: i.id, name: i.name, price: o.price ?? i.price, qty: 1, variantId: o.variantId || '', variantName: o.variantName || '', modifierIds: o.modifierIds || [], mods: o.modifiers || [] })
}
function addWithOptions(o) { add(optionsFor.value, o); optionsFor.value = null }
const tapAdd = (i) => (hasOpts(i) ? (optionsFor.value = i) : add(i))
const inc = (l) => { if (l.qty < 10) l.qty++ }
function dec(l) { // l is a cart line, or a plain item (an item without options has exactly one line)
  const idx = lines.value.findIndex((x) => x.key === (l.key || keyOf(l.id)))
  if (idx < 0) return
  if (lines.value[idx].qty > 1) lines.value[idx].qty--
  else lines.value.splice(idx, 1)
}
const fromPrice = (i) => (i.variants?.length ? Math.min(...i.variants.map((v) => v.price)) : i.price)

async function join() {
  busy.value = true
  try {
    await post(`/qr/t/${token}/join`, { guest_name: guest.value, pin: pin.value })
    showJoin.value = null
    await loadSession()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function order() {
  busy.value = true
  try {
    const r = await post('/qr/order', { items: lines.value.map((l) => ({ item_id: l.id, qty: l.qty, ...(l.variantId ? { variant_id: l.variantId } : {}), ...(l.modifierIds.length ? { modifier_ids: l.modifierIds } : {}) })) })
    lines.value = []
    cartOpen.value = false
    toast.ok(r.status === 'new' ? 'Order sent to the kitchen' : 'Order sent. The staff will confirm it shortly')
    await loadSession()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function askBill() {
  busy.value = true
  try { await post('/qr/request-bill'); toast.ok('We are bringing your bill'); await loadSession() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}

const upiLink = computed(() => {
  const b = bill.value
  if (!b?.upi_id) return ''
  return `upi://pay?pa=${encodeURIComponent(b.upi_id)}&pn=${encodeURIComponent(b.outlet)}&am=${(b.total / 100).toFixed(2)}&tn=${encodeURIComponent('Bill ' + b.invoice_no)}&cu=INR`
})
watch(upiLink, async (l) => { upiSvg.value = l ? await QRCode.toString(l, { type: 'svg', margin: 0 }) : '' }, { immediate: true })

const howSteps = computed(() => payFirst.value ? [
  { icon: HandPlatter, title: 'Pick dishes', text: 'Tap + on a dish. Choose a size or extras if it asks.' },
  { icon: CreditCard, title: 'Pay', text: 'Check your order and pay for it.' },
  { icon: BellRing, title: 'Get notified', text: 'The kitchen starts cooking. We tell you when it is ready.' },
] : [
  { icon: Users, title: 'Start', text: 'Tap "Start ordering". A waiter confirms your table.' },
  { icon: HandPlatter, title: 'Pick dishes', text: 'Tap + on a dish, then place your order.' },
  { icon: Receipt, title: 'Pay', text: 'Ask for the bill here. Pay at the counter or by UPI.' },
])
</script>

<template>
  <div class="page-wrap">
    <!-- wrong link -->
    <main v-if="invalid" class="state-box">
      <span class="sic"><CircleHelp :size="28" /></span>
      <h1>This QR link did not work</h1>
      <p class="muted">{{ invalid }}</p>
      <p class="muted">Please ask a waiter to help you.</p>
    </main>

    <!-- loading -->
    <div v-else-if="!info" class="skeleton" aria-busy="true" aria-label="Loading menu">
      <div class="sk" style="width: 55%; height: 24px" /><div class="sk" style="width: 26%" />
      <div v-for="n in 6" :key="n" class="skrow"><div class="sk round" /><div class="sk pic" /><div class="grow"><div class="sk" style="width: 70%" /><div class="sk" style="width: 30%" /></div></div>
    </div>

    <!-- finished (pay later only) -->
    <main v-else-if="ended" class="state-box">
      <span class="sic solid"><Check :size="28" /></span>
      <h1>Thank you!</h1>
      <p class="muted">Your payment is complete and this table's session has ended. We hope to see you again.</p>
    </main>

    <template v-else>
      <header ref="top" class="topbar">
        <div class="row1">
          <div class="brand"><h1>{{ info.outlet }}</h1><p>Table {{ info.table }}</p></div>
          <button v-if="hasVeg" class="vegbtn" :class="{ on: vegOnly }" :aria-pressed="vegOnly" @click="vegOnly = !vegOnly"><span class="vdot" /> Veg only</button>
          <button class="iconbtn" :aria-label="searchOpen ? 'Close search' : 'Search dishes'" @click="toggleSearch"><X v-if="searchOpen" :size="20" /><Search v-else :size="20" /></button>
          <button class="iconbtn" aria-label="Help and settings" @click="helpOpen = true"><CircleHelp :size="20" /></button>
        </div>
        <label v-if="searchOpen" class="search"><Search :size="18" /><input ref="searchBox" v-model="search" type="search" placeholder="Search dishes" aria-label="Search dishes" /></label>
      </header>

      <div class="cols">
        <nav class="rail" aria-label="Menu categories">
          <button v-for="c in cats" :id="'rail-' + c.id" :key="c.id" class="rcat" :class="{ on: cat === c.id && !searching, off: !c.items.length }" :aria-current="cat === c.id && !searching ? 'true' : undefined" @click="goTo(c)">
            <img v-if="c.image" :src="c.image" alt="" loading="lazy" /><span v-else class="letter" aria-hidden="true">{{ c.name.trim()[0] }}</span>
            <span class="rname">{{ c.name }}</span>
          </button>
        </nav>

        <main class="list">
          <component :is="strip.go ? 'button' : 'div'" v-if="strip" class="strip" role="status" @click="strip.go?.()">
            <component :is="strip.icon" :size="22" /><span class="grow"><b>{{ strip.title }}</b><small>{{ strip.text }}</small></span><ChevronRight v-if="strip.go" :size="18" />
          </component>

          <section v-for="s in sections" :id="'cat-' + s.id" :key="s.id" class="group" :aria-label="s.name || 'Search results'">
            <h2 v-if="s.name" class="ghead">{{ s.name }}</h2>
            <div class="rows">
              <MenuItemCard v-for="i in s.items" :key="i.id" :item="i" :qty="qty(i.id)" :can-order="canPick && !sess?.checkout" :has-options="hasOpts(i)" :show-frame="hasPhotos" :show-mark="mixedMenu"
                @add="tapAdd(i)" @inc="add(i)" @dec="dec(i)" @zoom="zoom = i" />
            </div>
          </section>
          <div v-if="!filtered.length" class="none">
            <template v-if="searching || vegOnly"><h2>No dishes found</h2><p class="muted">Try another word or clear the filters.</p><button class="btn btn-outline" @click="search = ''; vegOnly = false">Clear filters</button></template>
            <template v-else><h2>Nothing here yet</h2><p class="muted">Please ask your waiter what is available.</p></template>
          </div>
          <p v-else-if="info.taxes_extra" class="tax muted">Prices are before GST. Tax is added to the total.</p>
        </main>
      </div>

      <!-- floating cart -->
      <button v-if="canPick && count && !sess?.checkout" class="cartbar" @click="cartOpen = true">
        <span class="grow">View order · {{ count }}</span><span>{{ formatINR(total) }}</span>
      </button>
    </template>

    <PaySheet v-if="info && payFirst && cartOpen" :token="token" :info="info" :lines="lines" :checkout="sess?.checkout" :joined="ordering" @close="cartOpen = false" @inc="inc" @dec="dec" @session="setSession" />

    <!-- paid -->
    <Modal v-if="paidNo && !readyNo" title="Payment received" @close="paidNo = 0">
      <div class="center">
        <span class="sic solid"><Check :size="28" /></span>
        <h2>Order #{{ paidNo }} is in the kitchen</h2>
        <p class="muted">You can follow it at the top of the menu.</p>
        <NotifyCard :push-key="info.push_key" />
      </div>
      <template #footer><button class="btn btn-block" @click="paidNo = 0">Back to the menu</button></template>
    </Modal>

    <!-- ready -->
    <Modal v-if="readyNo" title="Order ready" @close="readyNo = 0">
      <div class="center"><span class="sic solid"><BellRing :size="28" /></span><h2>Order #{{ readyNo }} is ready</h2><p class="muted">It is on its way to Table {{ info.table }}. Enjoy your meal!</p></div>
      <template #footer><button class="btn btn-block" @click="readyNo = 0">Great</button></template>
    </Modal>

    <!-- everything about this table -->
    <Modal v-if="statusOpen" title="Your orders" @close="statusOpen = false">
      <div class="stack status">
        <NotifyCard v-if="live.some((o) => o.status !== 'ready')" :push-key="info.push_key" />
      <section v-if="ordering && bill" class="panel">
        <h2>Your bill</h2>
        <div class="sums">
          <div v-for="l in bill.lines" :key="l.id" class="line"><span class="grow">{{ l.weight_g ? formatWeight(l.weight_g) : l.qty + ' ×' }} {{ l.name }}<span v-if="lineExtras(l)" class="muted"> · {{ lineExtras(l) }}</span></span><span>{{ formatINR(l.unit_price * l.qty) }}</span></div>
          <hr />
          <div class="line muted"><span class="grow">Subtotal</span><span>{{ formatINR(bill.subtotal) }}</span></div>
          <div v-if="bill.discount" class="line muted"><span class="grow">Discount</span><span>-{{ formatINR(bill.discount) }}</span></div>
          <div v-if="bill.service_charge" class="line muted"><span class="grow">Service charge</span><span>{{ formatINR(bill.service_charge) }}</span></div>
          <template v-if="bill.document_type === 'tax_invoice'">
            <div class="line muted"><span class="grow">CGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ formatINR(bill.cgst) }}</span></div>
            <div class="line muted"><span class="grow">SGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ formatINR(bill.sgst) }}</span></div>
          </template>
          <div v-if="bill.round_off" class="line muted"><span class="grow">Round off</span><span>{{ formatINR(bill.round_off) }}</span></div>
          <div class="line grand"><span class="grow">To pay</span><span>{{ formatINR(bill.total) }}</span></div>
        </div>
        <template v-if="upiLink">
          <a class="btn btn-lg btn-block" :href="upiLink">Pay with a UPI app</a>
          <div class="scan">
            <div class="qr" v-html="upiSvg" />
            <p class="muted">Or scan this from another phone. After paying, show the confirmation to the staff. Your table closes once they confirm.</p>
          </div>
        </template>
        <p v-else class="muted">Please pay at the counter. The staff will help you.</p>
      </section>

      <section v-if="ordering && sess.orders?.length" class="panel">
        <div><OrderTracker v-for="k in sess.orders" :key="k.no" :order="k" /></div>
        <div v-if="sess.estimate && !bill" class="sums est">
          <div class="line muted"><span class="grow">Items</span><span>{{ formatINR(sess.estimate.subtotal) }}</span></div>
          <div v-if="sess.estimate.cgst" class="line muted"><span class="grow">GST</span><span>{{ formatINR(sess.estimate.cgst + sess.estimate.sgst) }}</span></div>
          <div class="line bold"><span class="grow">Total so far (approx.)</span><span>{{ formatINR(sess.estimate.total) }}</span></div>
        </div>
        <button v-if="!bill && !payFirst" class="btn btn-outline btn-block" :disabled="busy || sess.bill_requested" @click="askBill">
          <Receipt :size="18" /> {{ sess.bill_requested ? 'Bill requested. Please wait' : 'Request the bill' }}
        </button>
      </section>

      <section v-if="ordering && sess.table_pin" class="pinbox">
        <div class="grow"><b>Table PIN</b><p class="muted">Friends at your table can join with it</p></div>
        <div class="pin">{{ sess.table_pin }}</div>
      </section>
      </div>
    </Modal>

    <!-- how it works -->
    <Modal v-if="helpOpen" title="How to order" @close="helpOpen = false">
      <ol class="how">
        <li v-for="(s, n) in howSteps" :key="n"><component :is="s.icon" :size="22" :stroke-width="1.75" /><div><b>{{ s.title }}</b><p class="muted">{{ s.text }}</p></div></li>
      </ol>
      <button class="btn btn-outline btn-block" @click="toggleTheme"><Sun v-if="dark" :size="18" /><Moon v-else :size="18" /> {{ dark ? 'Use light colours' : 'Use dark colours' }}</button>
      <p class="muted" style="margin-top: 14px">Stuck? Call your waiter any time.</p>
      <template #footer><button class="btn btn-block" @click="helpOpen = false">Got it</button></template>
    </Modal>

    <Modal v-if="showJoin" :title="showJoin === 'new' ? 'Start ordering' : 'Join with table PIN'" @close="showJoin = null">
      <form id="joinform" class="stack" @submit.prevent="join">
        <label v-if="showJoin === 'new'" class="field"><span class="label">Your name (optional)</span><input class="input" v-model="guest" maxlength="40" placeholder="So the waiter knows who you are" /></label>
        <label v-else class="field"><span class="label">Table PIN</span><input class="input pininput" v-model="pin" inputmode="numeric" maxlength="4" required autofocus placeholder="••••" /></label>
        <p class="muted">{{ showJoin === 'new' ? 'A waiter will confirm your table before you can order.' : 'Ask the friend who started ordering. The 4 digits are on their screen.' }}</p>
        <button v-if="showJoin === 'new'" type="button" class="linkbtn" @click="showJoin = 'pin'">My friends already started. I have the table PIN</button>
      </form>
      <template #footer><button class="btn btn-secondary" @click="showJoin = null">Cancel</button><button class="btn" form="joinform" :disabled="busy">Continue</button></template>
    </Modal>

    <Modal v-if="zoom" :title="zoom.name" @close="zoom = null">
      <div class="stack">
        <img class="bigpic" :src="zoom.image" :alt="zoom.name" />
        <div class="zprice">{{ zoom.variants?.length ? 'from ' : '' }}{{ formatINR(fromPrice(zoom)) }}{{ zoom.sold_by === 'weight' ? ' / kg' : '' }}</div>
        <p v-if="zoom.description" class="muted">{{ zoom.description }}</p>
      </div>
      <template v-if="canPick && !sess?.checkout && zoom.sold_by !== 'weight'" #footer>
        <button class="btn btn-secondary" @click="zoom = null">Close</button>
        <button class="btn" @click="tapAdd(zoom); zoom = null">Add</button>
      </template>
    </Modal>

    <ItemOptions v-if="optionsFor" :item="optionsFor" :groups="info.modifier_groups || []" @add="addWithOptions" @close="optionsFor = null" />

    <Modal v-if="cartOpen && !payFirst" title="Your order" @close="cartOpen = false">
      <div v-if="lines.length">
        <div v-for="l in lines" :key="l.key" class="cline">
          <div class="grow"><b>{{ l.name }}</b><p v-if="lineExtras(l)" class="muted">{{ lineExtras(l) }}</p><p>{{ formatINR(l.qty * l.price) }}</p></div>
          <div class="mini"><button :aria-label="'Remove one ' + l.name" @click="dec(l)"><Minus :size="16" /></button><b>{{ l.qty }}</b><button :aria-label="'Add one more ' + l.name" @click="inc(l)"><Plus :size="16" /></button></div>
        </div>
        <div class="line grand"><span class="grow">Total (before tax)</span><span>{{ formatINR(total) }}</span></div>
        <p class="muted">The staff confirm your order, then it goes to the kitchen.</p>
      </div>
      <div v-else class="none"><h2>Your order is empty</h2><p class="muted">Go back to the menu and tap + on a dish.</p></div>
      <template #footer><button class="btn btn-secondary" @click="cartOpen = false">Back</button><button class="btn place" :disabled="busy || !lines.length" @click="order">Place order</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.page-wrap { max-width: 1100px; margin: 0 auto; --head: 72px; --railw: 94px; }
.grow { flex: 1; min-width: 0; }
h2 { font-size: 18px; font-weight: 700; letter-spacing: -.3px; line-height: 1.25; }
hr { border: 0; border-top: 1px solid var(--c-border); width: 100%; margin: 6px 0; }

.topbar { position: sticky; top: 0; z-index: 30; background: var(--c-surface); border-bottom: 1px solid var(--c-border); }
.row1 { min-height: var(--head); padding: 8px 8px 8px 16px; display: flex; align-items: center; gap: 4px; }
.brand { flex: 1; min-width: 0; padding-right: 6px; }
.brand h1 { font-size: 19px; font-weight: 700; letter-spacing: -.4px; line-height: 1.2; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.brand p { font-size: 13px; color: var(--c-text-muted); }
.iconbtn { flex-shrink: 0; width: 42px; height: 42px; border-radius: 12px; border: 0; background: transparent; display: grid; place-items: center; cursor: pointer; }
.iconbtn:hover { background: var(--c-hover); }

.cols { display: flex; align-items: flex-start; }
.rail { position: sticky; top: calc(var(--head) + 1px); flex: 0 0 var(--railw); width: var(--railw); height: calc(100dvh - var(--head) - 1px); padding-bottom: calc(96px + env(safe-area-inset-bottom)); overflow-y: auto; overscroll-behavior: contain; scrollbar-width: none; background: var(--qr-rail); border-right: 1px solid var(--c-border); }
.rail::-webkit-scrollbar { display: none; }
.rcat { width: 100%; padding: 12px 6px 12px 2px; border: 0; border-left: 4px solid transparent; background: transparent; display: flex; flex-direction: column; align-items: center; gap: 6px; cursor: pointer; color: var(--c-text-muted); }
.rcat img, .letter { width: 48px; height: 48px; border-radius: 50%; object-fit: cover; }
.letter { display: grid; place-items: center; font-size: 19px; font-weight: 700; background: var(--c-surface); border: 1px solid var(--c-border-strong); }
.rname { max-width: 100%; font-size: 13px; line-height: 1.25; font-weight: 500; text-align: center; overflow-wrap: break-word; hyphens: auto; }
.rcat.on { background: var(--c-surface); border-left-color: var(--c-primary); color: var(--c-accent-ink); }
.rcat.on .rname { font-weight: 700; }
.rcat.off { opacity: .45; }
#app .rcat:focus-visible { outline-offset: -3px; }

.list { flex: 1; min-width: 0; padding: 0 14px calc(112px + env(safe-area-inset-bottom)); }
.strip { width: 100%; margin-top: 12px; padding: 12px 14px; display: flex; align-items: center; gap: 12px; text-align: left; border: 0; border-radius: 14px; background: var(--qr-tint); color: var(--c-text); }
button.strip { cursor: pointer; }
.strip b { display: block; font-weight: 600; line-height: 1.3; }
.strip small { font-size: 13px; color: var(--c-text-muted); }
.strip svg { flex-shrink: 0; color: var(--c-accent-ink); }

/* full-page messages: wrong link, thank you */
.state-box { min-height: 80dvh; max-width: 400px; margin: 0 auto; padding: 0 20px; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 10px; text-align: center; }
.state-box h1 { font-size: 26px; font-weight: 700; letter-spacing: -.6px; }
.sic { width: 64px; height: 64px; margin-bottom: 6px; border-radius: 50%; display: grid; place-items: center; border: 1px solid var(--c-border-strong); }
.sic.solid { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.center { display: flex; flex-direction: column; align-items: center; gap: 8px; text-align: center; }
.center .notify { margin-top: 12px; text-align: left; align-self: stretch; }

.panel { display: flex; flex-direction: column; gap: 14px; }
.panel > h2 { font-size: 17px; }
.pinbox { display: flex; align-items: center; gap: 12px; padding: 12px 16px; border: 1px solid var(--c-border); border-radius: 14px; }
.pinbox p { font-size: 13px; }
.pin { font-size: 26px; font-weight: 700; letter-spacing: 5px; margin-right: -5px; }
.pininput { font-size: 26px; font-weight: 600; text-align: center; letter-spacing: 12px; }

.sums { display: flex; flex-direction: column; gap: 6px; }
.est { border-top: 1px solid var(--c-border); padding-top: 14px; }
.line { display: flex; gap: 12px; align-items: baseline; }
.line.grand { padding: 10px 0 4px; font-size: 20px; font-weight: 700; letter-spacing: -.4px; }
.scan { display: flex; align-items: center; gap: 16px; }
.scan p { font-size: 13px; }
.qr { width: 132px; height: 132px; flex-shrink: 0; padding: 8px; background: var(--c-paper); color: var(--c-paper-ink); border-radius: 12px; box-sizing: content-box; }
.qr :deep(svg) { width: 100%; height: 100%; display: block; }

.search { display: flex; align-items: center; gap: 10px; margin: 0 14px 12px; padding: 0 14px; height: 46px; border-radius: 12px; border: 1px solid transparent; background: var(--qr-rail); color: var(--c-text-muted); }
.search:focus-within { border-color: var(--c-accent-ink); }
.search input { flex: 1; min-width: 0; height: 100%; border: 0; outline: 0; background: transparent; font-size: 16px; color: var(--c-text); }
.search input::placeholder { color: var(--c-text-muted); }
.search input::-webkit-search-cancel-button { display: none; }
.vegbtn { flex-shrink: 0; display: inline-flex; align-items: center; gap: 7px; padding: 0 12px; height: 40px; border: 1px solid var(--c-border-strong); border-radius: 12px; background: transparent; font-weight: 500; font-size: 13px; cursor: pointer; white-space: nowrap; }
.vegbtn.on { border-color: var(--c-veg-mark); box-shadow: inset 0 0 0 1px var(--c-veg-mark); font-weight: 600; }
.vdot { width: 15px; height: 15px; border: 1.5px solid var(--c-veg-mark); border-radius: 3px; display: grid; place-items: center; }
.vdot::after { content: ''; width: 7px; height: 7px; border-radius: 50%; background: var(--c-veg-mark); }

.tax { padding: 18px 0; font-size: 13px; }
.group { scroll-margin-top: var(--head); }
.ghead { padding: 20px 0 4px; font-size: 19px; }
.rows > :last-child { border-bottom: 0; }
.none { padding: 56px 16px; display: flex; flex-direction: column; align-items: center; gap: 6px; text-align: center; }
.none .btn { margin-top: 12px; }

.cartbar {
  position: fixed; left: 14px; right: 14px; bottom: calc(14px + env(safe-area-inset-bottom)); max-width: 480px; margin: 0 auto; z-index: 40;
  display: flex; align-items: center; gap: 12px; min-height: 56px; padding: 0 20px; border-radius: 14px; border: 0; text-align: left;
  cursor: pointer; font-weight: 700; font-size: 16px; background: var(--c-primary); color: var(--c-on-primary); box-shadow: 0 10px 28px var(--c-shadow), 0 2px 6px var(--c-shadow);
  animation: rise .3s var(--qr-ease);
}
.cartbar:hover { background: var(--c-primary-hover); }
@keyframes rise { from { transform: translateY(24px); opacity: 0; } }

.how { list-style: none; margin: 0 0 16px; padding: 0; }
.how li { display: flex; gap: 16px; padding: 14px 0; border-bottom: 1px solid var(--c-border); }
.how svg { flex-shrink: 0; margin-top: 1px; }
.linkbtn { align-self: flex-start; min-height: 40px; padding: 0; border: 0; background: transparent; font-weight: 500; text-align: left; text-decoration: underline; text-underline-offset: 3px; cursor: pointer; }
.bigpic { width: 100%; max-height: 56dvh; object-fit: cover; border-radius: 16px; }
.zprice { font-size: 20px; font-weight: 700; letter-spacing: -.4px; }

.cline { display: flex; align-items: center; gap: 16px; padding: 14px 0; border-bottom: 1px solid var(--c-border); }
.cline .grow > b { font-weight: 600; }
.mini { display: flex; align-items: center; border: 1px solid var(--c-border-strong); border-radius: 12px; }
.mini button { width: 40px; height: 40px; border: 0; background: transparent; display: grid; place-items: center; cursor: pointer; }
.mini b { min-width: 20px; text-align: center; }
.place { flex-grow: 2; }

.skeleton { padding: 22px 16px; display: flex; flex-direction: column; gap: 10px; }
.sk { height: 14px; background: var(--c-secondary); border-radius: 10px; animation: shimmer 1.2s ease-in-out infinite alternate; }
.skrow { display: flex; align-items: center; gap: 14px; padding: 12px 0; }
.skrow .grow { display: flex; flex-direction: column; gap: 10px; }
.sk.round { width: 48px; height: 48px; border-radius: 50%; margin: 0 10px; }
.sk.pic { width: 76px; height: 76px; border-radius: 14px; }
@keyframes shimmer { to { opacity: .45; } }

/* tablet and laptop: wider rail, dishes in two columns */
@media (min-width: 820px) {
  .page-wrap { --railw: 132px; --head: 84px; border-inline: 1px solid var(--c-border); }
  .row1 { padding: 12px 16px 12px 24px; }
  .brand h1 { font-size: 24px; }
  .rcat img, .letter { width: 64px; height: 64px; }
  .rname { font-size: 14px; }
  .list { padding-inline: 28px; }
  .rows { display: grid; grid-template-columns: 1fr 1fr; column-gap: 32px; }
  .rows > * { border-bottom: 1px solid var(--c-border) !important; }
  .search { margin-inline: 24px; }
}
</style>
