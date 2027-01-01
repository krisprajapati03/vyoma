<script setup>
/**
 * The guest's phone. The menu is the base page; welcome, order, tracking and bill open as full pages over it
 * (the page name is in the address after "#", so the phone's own back button works).
 * Pay at the end: scan -> ask for the table -> staff approve -> order -> follow it -> bill -> pay.
 * Pay first (Admin setting): scan -> pick dishes -> pay -> the order goes to the kitchen -> notification when it is ready.
 * Security lives on the server: the table always comes from this phone's own session, never from this page.
 */
import { ref, computed, watch, nextTick, onMounted, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import QRCode from 'qrcode'
import { Search, X, Users, Receipt, Check, CreditCard, HandPlatter, Bell, BellRing, ChevronRight, CircleHelp, Clock, Heart, QrCode, Smartphone, Sun, Moon } from '@lucide/vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { beep } from '@shared/api/stream'
import { setTheme, applyAccent } from '@shared/theme/palette.js'
import Modal from '@shared/ui/Modal.vue'
import { rupees } from '../rupees'
import Screen from '../components/Screen.vue'
import StepLine from '../components/StepLine.vue'
import BigNote from '../components/BigNote.vue'
import DishPhoto from '../components/DishPhoto.vue'
import FoodMark from '../components/FoodMark.vue'
import MenuItemCard from '../components/MenuItemCard.vue'
import OptionsSheet from '../components/OptionsSheet.vue'
import OrderCard from '../components/OrderCard.vue'
import CartScreen from '../components/CartScreen.vue'
import NotifyCard from '../components/NotifyCard.vue'

const route = useRoute()
const router = useRouter()
const toast = useToast()
const token = route.params.token

const info = ref(null)
const ready = ref(false)         // menu and session are both loaded
const invalid = ref('')
const sess = ref(null)
const cat = ref('')              // the category in view (highlighted in the tabs)
const search = ref('')
const vegOnly = ref(false)
const lines = ref([])
const searchOpen = ref(false)
const readyNo = ref(0)           // order number that has just become ready
const sentNo = ref(0)            // order number that has just been sent (or paid)
const declined = ref(false)      // the staff did not open the table
const busy = ref(false)
const guest = ref('')
const pin = ref('')
const upiSvg = ref('')
const wasActive = ref(false)
const lastBill = ref(null)       // kept for the thank-you page: the session is gone by then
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
  const wasWaiting = waiting.value
  sess.value = s
  if (s.state === 'active' && s.device === 'active') wasActive.value = true
  if (s.bill) lastBill.value = { no: s.bill.invoice_no, total: s.bill.total, table: s.table }
  // the kitchen pressed "Ready": ring here too (the phone notification comes from the server)
  for (const o of s.orders || []) {
    const old = before?.orders?.find((x) => x.no === o.no)
    if (o.status === 'ready' && old && old.status !== 'ready') { readyNo.value = o.no; beep(); navigator.vibrate?.([200, 100, 200]) }
  }
  followPayment(s)
  if (!before) return
  if (wasWaiting && ordering.value) { zoom.value = null; closeSearch(); go('approved') }
  else if (wasWaiting && s.state === 'none') { zoom.value = null; declined.value = true }
  else if (page.value === 'sent' && sentOrder.value && ['preparing', 'ready', 'served'].includes(sentOrder.value.status)) go('orders')
  else if (page.value === 'orders' && s.bill && !before.bill) go('bill')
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
      sentNo.value = newest
      go('sent')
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
  // first visit at a table that staff must open: start with the welcome page
  if (!page.value && allowed.value.welcome) await router.replace({ path: route.path, hash: '#welcome' })
  ready.value = true
  timer = setInterval(() => { if (visible()) loadSession() }, 8000)
  menuTimer = setInterval(() => { if (visible()) loadInfo() }, 45000) // new colour, prices, sold-out dishes
  document.addEventListener('visibilitychange', wake)
  addEventListener('scroll', spy, { passive: true })
})
onBeforeUnmount(() => { clearInterval(timer); clearInterval(menuTimer); document.removeEventListener('visibilitychange', wake); removeEventListener('scroll', spy); document.documentElement.classList.remove('locked') })

const toggleTheme = () => { dark.value = !dark.value; setTheme(dark.value ? 'dark' : 'light'); applyAccent(info.value?.accent) }

const ordering = computed(() => sess.value?.state === 'active' && sess.value?.device === 'active')
const waiting = computed(() => (!!sess.value && sess.value.state === 'pending') || sess.value?.device === 'pending')
const canPick = computed(() => !!info.value?.ordering_enabled && (payFirst.value || ordering.value))
const ended = computed(() => !payFirst.value && wasActive.value && sess.value?.state === 'none')
const bill = computed(() => sess.value?.bill)
// newest first (the server lists them that way only when guests pay first)
const orders = computed(() => { const l = sess.value?.orders || []; return payFirst.value ? l : [...l].reverse() })
const live = computed(() => orders.value.filter((o) => o.status !== 'served'))
const sentOrder = computed(() => orders.value.find((o) => o.no === sentNo.value))

// ---- pages over the menu ----
const allowed = computed(() => {
  const ask = !!info.value?.ordering_enabled && !payFirst.value && !!sess.value && !ordering.value && !waiting.value
  return { welcome: ask, join: ask, approved: ordering.value && !payFirst.value, cart: canPick.value, sent: !!sentNo.value && !!sentOrder.value, orders: ordering.value && orders.value.length > 0, bill: ordering.value && !!bill.value, help: true }
})
const page = computed(() => { const p = route.hash.slice(1); return allowed.value[p] ? p : '' })
// from the menu a page is added to the history; from one page to the next it takes its place, so "back" always means the menu
function go(p) {
  const to = { path: route.path, hash: p ? '#' + p : '' }
  return page.value ? router.replace(to) : router.push(to)
}
function toMenu() { if (history.state?.back === route.path) router.back(); else router.replace({ path: route.path }) }
watch(() => !!page.value || !!readyNo.value || declined.value, (on) => document.documentElement.classList.toggle('locked', on), { immediate: true })

// the one line above the menu that says what is happening / what to do next
const stateText = { pending_approval: 'is with the staff', new: 'is in the kitchen', preparing: 'is being cooked', ready: 'is ready' }
const strip = computed(() => {
  if (!info.value?.ordering_enabled) return { icon: CircleHelp, title: 'Please order with your waiter', text: 'Ordering from your phone is not available here.' }
  if (sess.value?.checkout) return { icon: CreditCard, title: 'Finish your payment', text: rupees(sess.value.checkout.amount) + (sess.value.checkout.claimed ? ', the cashier is checking it' : ' to pay'), go: 'cart' }
  if (ordering.value && bill.value) return { icon: Receipt, title: 'Your bill is ready', text: rupees(bill.value.total) + ' to pay', go: 'bill' }
  if (live.value.length) return { icon: live.value.some((o) => o.status === 'ready') ? BellRing : HandPlatter, title: `Order #${live.value[0].no} ${stateText[live.value[0].status] || live.value[0].status}`, text: live.value.length > 1 ? `and ${live.value.length - 1} more. Tap to see` : 'Tap to follow it', go: 'orders' }
  if (orders.value.length) return { icon: Check, title: 'Your orders', text: payFirst.value ? 'Served. Enjoy your meal' : 'Served. Tap to see them or ask for the bill', go: 'orders' }
  if (payFirst.value || ordering.value) return null
  if (waiting.value) return { icon: Clock, title: 'Waiting for the staff', text: `You can order as soon as Table ${info.value.table} is approved.` }
  return { icon: HandPlatter, title: 'Ask for the table to order', text: 'It takes one tap. You can look at the menu first.', go: 'welcome' }
})

// ---- menu: one section per category; the tabs follow the scrolling ----
const allItems = computed(() => info.value?.items || [])
const searching = computed(() => search.value.trim().length > 0)
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return allItems.value.filter((i) => (!vegOnly.value || i.food_type === 'veg') && (!q || i.name.toLowerCase().includes(q) || (i.description || '').toLowerCase().includes(q)))
})
const cats = computed(() => (info.value?.categories || []).map((c) => {
  return { ...c, items: filtered.value.filter((i) => i.category_id === c.id) }
}))
const sections = computed(() => (searching.value ? [{ id: 'x', name: '', items: filtered.value }] : cats.value.filter((c) => c.items.length)))

const top = ref(null) // the sticky top bar
let still = 0         // while a tap scrolls the page, the tabs do not follow
function spy() {
  if (searchOpen.value || page.value || Date.now() < still) return
  const line = (top.value?.offsetHeight || 0) + 40
  let now = sections.value[0]?.id || ''
  for (const s of sections.value) { const el = document.getElementById('cat-' + s.id); if (el && el.getBoundingClientRect().top <= line) now = s.id }
  if (innerHeight + scrollY >= document.documentElement.scrollHeight - 4 && scrollY > 0) now = sections.value.at(-1)?.id || now
  if (now !== cat.value) { cat.value = now; showTab(now) }
}
watch(sections, () => nextTick(spy))
const tabs = ref(null)
function showTab(id) { const b = tabs.value, t = document.getElementById('tab-' + id); if (b && t) b.scrollTo({ left: t.offsetLeft - b.offsetLeft - 20, behavior: 'smooth' }) }
async function goTo(c) {
  if (!c.items.length) vegOnly.value = false
  await nextTick()
  cat.value = c.id
  showTab(c.id)
  still = Date.now() + 700
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches
  document.getElementById('cat-' + c.id)?.scrollIntoView({ behavior: calm ? 'auto' : 'smooth', block: 'start' })
}
const searchBox = ref(null)
function openSearch() { searchOpen.value = true; nextTick(() => { scrollTo(0, 0); searchBox.value?.focus() }) }
function closeSearch() { searchOpen.value = false; search.value = '' }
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
  const n = o.qty || 1
  const key = keyOf(i.id, o)
  const l = lines.value.find((x) => x.key === key)
  if (l) l.qty = Math.min(10, l.qty + n)
  else lines.value.push({ key, id: i.id, name: i.name, price: o.price ?? i.price, qty: n, variantId: o.variantId || '', variantName: o.variantName || '', modifierIds: o.modifierIds || [], mods: o.modifiers || [] })
}
function addWithOptions(o) { add(optionsFor.value, o); optionsFor.value = null }
const tapAdd = (i) => (hasOpts(i) ? (optionsFor.value = i) : add(i))
const inc = (l) => { if (l.qty < 10) l.qty++ }
function dec(l) {
  const idx = lines.value.findIndex((x) => x.key === l.key)
  if (idx < 0) return
  if (lines.value[idx].qty > 1) lines.value[idx].qty--
  else lines.value.splice(idx, 1)
}
// minus on a dish in the menu takes one off the size that was added last
const decItem = (i) => { const l = lines.value.findLast((x) => x.id === i.id); if (l) dec(l) }
const photos = computed(() => Object.fromEntries(allItems.value.filter((i) => i.image).map((i) => [i.id, i.image])))
const photoOf = (o) => { const n = o?.items?.[0]?.name; return allItems.value.find((i) => i.name === n)?.image || '' }
const fromPrice = (i) => (i.variants?.length ? Math.min(...i.variants.map((v) => v.price)) : i.price)

async function join() {
  busy.value = true
  try {
    await post(`/qr/t/${token}/join`, { guest_name: guest.value, pin: page.value === 'join' ? pin.value : '' })
    declined.value = false
    pin.value = ''
    await loadSession()
    toMenu()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function placed(r) {
  lines.value = []
  await loadSession()
  sentNo.value = r.kot_no
  if (!sentOrder.value) toast.ok('Your order is sent')
  go(sentOrder.value ? 'sent' : '')
}

async function askBill() {
  busy.value = true
  try { await post('/qr/request-bill'); toast.ok('We are bringing your bill'); await loadSession() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}
function payAtCounter() { toast.ok(`Please pay at the counter and tell them Table ${info.value.table}`); toMenu() }

const upiLink = computed(() => {
  const b = bill.value
  if (!b?.upi_id) return ''
  return `upi://pay?pa=${encodeURIComponent(b.upi_id)}&pn=${encodeURIComponent(b.outlet)}&am=${(b.total / 100).toFixed(2)}&tn=${encodeURIComponent('Bill ' + b.invoice_no)}&cu=INR`
})
watch(upiLink, async (l) => { upiSvg.value = l ? await QRCode.toString(l, { type: 'svg', margin: 0 }) : '' }, { immediate: true })

// ---- tracking page ----
const now = computed(() => live.value[0])
const stepAt = computed(() => {
  const s = now.value?.status
  if (payFirst.value) return !now.value || s === 'ready' ? 3 : 2
  return bill.value ? 4 : !now.value || s === 'ready' ? 3 : s === 'preparing' ? 2 : 1
})
const heroText = { pending_approval: 'The staff are confirming it', new: 'The kitchen has it', preparing: 'Your food is being cooked', ready: 'Your food is ready' }
const friendsPin = computed(() => (ordering.value && !payFirst.value && sess.value.table_pin) || '')

const howSteps = computed(() => payFirst.value ? [
  ['Add dishes', 'Sizes and extras are asked when needed.'],
  ['Pay', 'Check your order and pay for it.'],
  ['Follow it here', 'See when it is cooking. We tell you when it is ready.'],
] : [
  ['Ask for the table', 'The staff open it for you.'],
  ['Add dishes', 'Sizes and extras are asked when needed.'],
  ['Place the order', 'It goes to the kitchen.'],
  ['Follow it here', 'See when it is cooking and when it is ready.'],
  ['Ask for the bill', 'Pay by UPI, or at the counter.'],
])
</script>

<template>
  <!-- the code does not work -->
  <Screen v-if="invalid" title="Scan to order">
    <BigNote :icon="QrCode" title="This code did not work" text="It may be old. Please scan the one on your table again, or ask a waiter to help you." />
    <p class="muted small mid">{{ invalid }}</p>
    <template #foot><router-link class="btn" to="/">How to scan</router-link></template>
  </Screen>

  <!-- loading -->
  <div v-else-if="!info || !ready" class="splash" aria-busy="true" aria-label="Loading the menu"><b>{{ info?.outlet || 'Opening the menu' }}</b><i /></div>

  <!-- paid and closed -->
  <Screen v-else-if="ended" title="Thank you" :sub="info.outlet">
    <BigNote :icon="Heart" strong :title="guest ? 'Thank you, ' + guest : 'Thank you'" :text="(lastBill ? 'Your payment was received. ' : '') + 'We hope to see you again soon.'" />
    <div v-if="lastBill" class="kard facts">
      <div class="line"><span class="grow muted">Paid</span><b>{{ rupees(lastBill.total) }}</b></div>
      <div class="line"><span class="grow muted">Bill number</span><b>{{ lastBill.no }}</b></div>
      <div class="line"><span class="grow muted">Table</span><b>{{ lastBill.table }}</b></div>
    </div>
    <p class="muted small mid">This table is closed now. Scan the code again to order.</p>
  </Screen>

  <template v-else>
    <!-- ======== the menu ======== -->
    <div class="menu" :inert="!!page || !!readyNo || declined">
      <header ref="top" class="topbar">
        <div class="deep">
          <div v-if="searchOpen" class="row1">
            <label class="search"><Search :size="20" /><input ref="searchBox" v-model="search" type="search" placeholder="Search dishes" aria-label="Search dishes" /></label>
            <button class="ibtn" aria-label="Close search" @click="closeSearch"><X :size="22" /></button>
          </div>
          <div v-else class="row1">
            <div class="grow brand"><h1>{{ info.outlet }}</h1><p>Table {{ info.table }}</p></div>
            <button v-if="info.ordering_enabled" class="ibtn" aria-label="Search dishes" @click="openSearch"><Search :size="22" /></button>
            <button v-if="info.ordering_enabled" class="ibtn" aria-label="How to order" @click="go('help')"><CircleHelp :size="22" /></button>
          </div>
        </div>
        <div class="tabs">
          <div v-if="searchOpen" class="found">
            <button v-if="hasVeg" class="chip" :class="{ on: vegOnly }" :aria-pressed="vegOnly" @click="vegOnly = !vegOnly"><FoodMark type="veg" /> Veg only</button>
            <span class="grow muted small" role="status">{{ filtered.length }} {{ filtered.length === 1 ? 'dish' : 'dishes' }}</span>
          </div>
          <nav v-else ref="tabs" aria-label="Menu categories">
            <button v-if="vegOnly" class="chip" aria-label="Veg only is on. Show all dishes" @click="vegOnly = false"><FoodMark type="veg" /> Veg only <X :size="16" /></button>
            <button v-for="c in cats" :id="'tab-' + c.id" :key="c.id" class="chip" :class="{ on: cat === c.id, off: !c.items.length }" :aria-current="cat === c.id ? 'true' : undefined" @click="goTo(c)">{{ c.name }}</button>
          </nav>
        </div>
      </header>

      <main class="list">
        <component :is="strip.go ? 'button' : 'div'" v-if="strip && !searchOpen" class="strip soft" role="status" @click="strip.go && go(strip.go)">
          <span class="ibox deep"><component :is="strip.icon" :size="22" /></span><span class="grow"><b>{{ strip.title }}</b><small>{{ strip.text }}</small></span><ChevronRight v-if="strip.go" :size="20" />
        </component>

        <section v-for="s in sections" :id="'cat-' + s.id" :key="s.id" class="group" :aria-label="s.name || 'Search results'">
          <h2 v-if="s.name">{{ s.name }}</h2>
          <div class="rows">
            <MenuItemCard v-for="i in s.items" :key="i.id" :item="i" :qty="qty(i.id)" :can-order="canPick && !sess?.checkout" :show-frame="hasPhotos" :show-mark="mixedMenu"
              @add="tapAdd(i)" @dec="decItem(i)" @zoom="zoom = i" />
          </div>
        </section>
        <div v-if="info.ordering_enabled && !filtered.length" class="none kard">
          <template v-if="searching || vegOnly"><b>No dishes found</b><p class="muted small">Try another word, or go back to the full menu.</p><button class="btn btn-outline" @click="closeSearch(); vegOnly = false">See the full menu</button></template>
          <template v-else><b>Nothing here yet</b><p class="muted small">Please ask your waiter what is available.</p></template>
        </div>
        <p v-else-if="info.taxes_extra && filtered.length" class="muted small">Prices are before GST. Tax is added to the total.</p>
      </main>

      <button v-if="canPick && count && !sess?.checkout" class="cartbar" @click="go('cart')">
        <span class="n">{{ count }}</span><span class="grow">View order</span><b>{{ rupees(total) }}</b><ChevronRight :size="18" />
      </button>
    </div>

    <!-- ======== pages over the menu ======== -->
    <Screen v-if="declined" title="Table" :sub="'Table ' + info.table">
      <BigNote :icon="CircleHelp" title="The table was not opened" text="Please speak to a waiter. You may be sitting at a table that is booked." />
      <template #foot><button class="btn" @click="declined = false; go('welcome')">Ask again</button><button class="btn btn-outline" @click="declined = false; go('')">Look at the menu</button></template>
    </Screen>

    <Screen v-else-if="page === 'welcome'" key="welcome" :title="info.outlet" :sub="'Table ' + info.table">
      <template #right><button class="ibtn" aria-label="How to order" @click="go('help')"><CircleHelp :size="22" /></button></template>
      <StepLine :at="0" />
      <div class="hero"><DishPhoto :src="allItems.find((i) => i.image)?.image" :size="150" round /></div>
      <h2 class="big">Welcome to Table {{ info.table }}</h2>
      <p class="muted">Tell us your name and the staff will open the table for you. After that you can order from this phone.</p>
      <form id="ask" @submit.prevent="join"><label class="field"><span class="label">Your name</span><input v-model.trim="guest" class="input" maxlength="40" autocomplete="given-name" placeholder="So we know who is ordering" /></label></form>
      <template #foot>
        <button class="btn" form="ask" :disabled="busy">Ask for this table</button>
        <button class="btn btn-outline" @click="toMenu">Look at the menu first</button>
        <button class="btn btn-link" @click="go('join')">My friend already opened this table</button>
      </template>
    </Screen>

    <Screen v-else-if="page === 'join'" key="join" :title="info.outlet" :sub="'Table ' + info.table" back @back="go('welcome')">
      <BigNote :icon="Users" :title="'Join Table ' + info.table" text="The table is already open. Ask the first guest for the PIN on their phone." />
      <form id="withpin" class="stack" @submit.prevent="join">
        <label class="field"><span class="label">Your name</span><input v-model.trim="guest" class="input" maxlength="40" autocomplete="given-name" placeholder="Optional" /></label>
        <label class="field"><span class="label">Table PIN</span><input v-model="pin" class="input pinin" inputmode="numeric" pattern="[0-9]{4}" maxlength="4" autocomplete="off" required placeholder="••••" /></label>
      </form>
      <template #foot><button class="btn" form="withpin" :disabled="busy">Join the table</button></template>
    </Screen>

    <Screen v-else-if="page === 'approved'" key="approved" :title="info.outlet" :sub="'Table ' + info.table">
      <StepLine :at="1" />
      <BigNote :icon="Check" strong :title="'Your table is ready' + (guest ? ', ' + guest : '')" :text="friendsPin ? 'Start your order now. Your friends can order too with this table PIN.' : 'Start your order now.'" />
      <div v-if="friendsPin" class="kard pinbox"><span class="muted">Table PIN for friends</span><strong>{{ friendsPin }}</strong><span class="muted small">They scan the same code and type this PIN.</span></div>
      <template #foot><button class="btn" @click="toMenu">Start my order</button></template>
    </Screen>

    <CartScreen v-else-if="page === 'cart'" :token="token" :info="info" :lines="lines" :photos="photos" :checkout="sess?.checkout" :joined="ordering" @close="toMenu" @inc="inc" @dec="dec" @session="setSession" @placed="placed" />

    <Screen v-else-if="page === 'sent'" key="sent" :title="payFirst ? 'Payment received' : 'Order placed'" :sub="'Table ' + info.table">
      <BigNote v-if="sentOrder.status === 'pending_approval'" :icon="Check" strong :title="`Order #${sentNo} is sent`" text="The staff confirm it first, then it goes to the kitchen. We tell you here when cooking starts." />
      <BigNote v-else :icon="Check" strong :title="`Order #${sentNo} is in the kitchen`" text="The chef can see it now. We tell you here when cooking starts." />
      <NotifyCard :push-key="info.push_key" />
      <OrderCard :order="sentOrder"><div v-if="sess.estimate && orders.length === 1" class="line total"><span class="grow">{{ sess.estimate.cgst ? 'Total with GST' : 'Total' }}</span><span>{{ rupees(sess.estimate.total) }}</span></div></OrderCard>
      <template #foot><button class="btn" @click="go('orders')">Follow my order</button></template>
    </Screen>

    <Screen v-else-if="page === 'orders'" key="orders" title="Your order" :sub="'Table ' + info.table" back @back="toMenu">
      <StepLine :at="stepAt" :pay-first="payFirst" />
      <div v-if="now" class="soft cooking" role="status"><div class="grow"><span>Order #{{ now.no }}</span><h2>{{ heroText[now.status] || now.status }}</h2></div><DishPhoto :src="photoOf(now)" :size="88" round /></div>
      <BigNote v-else :icon="HandPlatter" title="Enjoy your meal" :text="payFirst ? 'Everything is on the table.' : 'Everything is on the table. Order more, or ask for the bill when you are done.'" />
      <OrderCard v-for="o in orders" :key="o.no" :order="o" />
      <div v-if="sess.estimate && !bill" class="soft sums sofar">
        <div class="line"><span class="grow">Items</span><span>{{ rupees(sess.estimate.subtotal) }}</span></div>
        <div v-if="sess.estimate.service_charge" class="line"><span class="grow">Service charge</span><span>{{ rupees(sess.estimate.service_charge) }}</span></div>
        <div v-if="sess.estimate.cgst" class="line"><span class="grow">GST</span><span>{{ rupees(sess.estimate.cgst + sess.estimate.sgst) }}</span></div>
        <div class="line big"><span class="grow">So far</span><span>{{ rupees(sess.estimate.total) }}</span></div>
      </div>
      <NotifyCard v-if="live.some((o) => o.status !== 'ready')" :push-key="info.push_key" />
      <div v-if="friendsPin" class="kard pinrow"><span class="grow"><b>Table PIN</b><small class="muted">Friends at your table join with it</small></span><strong>{{ friendsPin }}</strong></div>
      <template #foot>
        <button v-if="bill" class="btn" @click="go('bill')">See your bill</button>
        <button v-else-if="!payFirst" class="btn" :class="{ 'btn-outline': now }" :disabled="busy || sess.bill_requested" @click="askBill">{{ sess.bill_requested ? 'Your bill is on the way' : 'Ask for the bill' }}</button>
        <button class="btn btn-outline" @click="toMenu">Order something more</button>
      </template>
    </Screen>

    <Screen v-else-if="page === 'bill'" key="bill" title="Your bill" :sub="'Table ' + info.table" back @back="toMenu">
      <StepLine :at="4" />
      <div class="kard bill">
        <div class="bh"><b>{{ bill.outlet }}</b><span class="muted small">{{ bill.document_type === 'tax_invoice' ? 'Tax invoice' : 'Bill of supply' }} {{ bill.invoice_no }}</span><span class="muted small">Table {{ info.table }}</span></div>
        <ul>
          <li v-for="l in bill.lines" :key="l.id"><span class="q">{{ l.weight_g ? formatWeight(l.weight_g) : l.qty + ' ×' }}</span><span class="grow">{{ l.name }}<small v-if="lineExtras(l)" class="muted">{{ lineExtras(l) }}</small></span><span>{{ rupees(l.unit_price * l.qty) }}</span></li>
        </ul>
        <div class="sums">
          <div class="line muted"><span class="grow">Items</span><span>{{ rupees(bill.subtotal) }}</span></div>
          <div v-if="bill.discount" class="line muted"><span class="grow">Discount</span><span>-{{ rupees(bill.discount) }}</span></div>
          <div v-if="bill.service_charge" class="line muted"><span class="grow">Service charge</span><span>{{ rupees(bill.service_charge) }}</span></div>
          <template v-if="bill.document_type === 'tax_invoice'">
            <div class="line muted"><span class="grow">CGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ rupees(bill.cgst) }}</span></div>
            <div class="line muted"><span class="grow">SGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ rupees(bill.sgst) }}</span></div>
          </template>
          <div v-if="bill.round_off" class="line muted"><span class="grow">Round off</span><span>{{ rupees(bill.round_off) }}</span></div>
          <div class="line grand"><span class="grow">Total</span><span>{{ rupees(bill.total) }}</span></div>
        </div>
      </div>
      <div v-if="upiLink" class="kard upi"><div class="upiqr" v-html="upiSvg" /><div class="grow"><b>Pay by UPI</b><p class="muted small">Open your app, or scan from another phone. Then show the confirmation to the staff.</p></div></div>
      <p v-else class="muted">Please pay at the counter. The staff will help you.</p>
      <template #foot>
        <a v-if="upiLink" class="btn" :href="upiLink"><Smartphone :size="20" /> Pay {{ rupees(bill.total) }}</a>
        <button class="btn" :class="{ 'btn-outline': upiLink }" @click="payAtCounter">I will pay at the counter</button>
      </template>
    </Screen>

    <Screen v-else-if="page === 'help'" key="help" title="How to order" :sub="howSteps.length + ' short steps'" back @back="toMenu">
      <ol class="how"><li v-for="([t, d], n) in howSteps" :key="t" class="kard"><b class="ibox">{{ n + 1 }}</b><span class="grow"><b>{{ t }}</b><small class="muted">{{ d }}</small></span></li></ol>
      <div v-if="friendsPin" class="kard pinrow"><span class="grow"><b>Table PIN</b><small class="muted">Friends at your table join with it</small></span><strong>{{ friendsPin }}</strong></div>
      <button class="btn btn-outline" @click="toggleTheme"><Sun v-if="dark" :size="18" /><Moon v-else :size="18" /> {{ dark ? 'Use light colours' : 'Use dark colours' }}</button>
      <p class="muted mid">Stuck? Call your waiter any time.</p>
      <template #foot><button class="btn" @click="toMenu">Got it</button></template>
    </Screen>

    <!-- the food is ready -->
    <section v-if="readyNo" class="ring" role="alertdialog" aria-modal="true" aria-label="Your food is ready">
      <div class="mid">
        <div class="plate"><DishPhoto :src="photoOf(orders.find((o) => o.no === readyNo))" :size="210" round /><span><Bell :size="30" /></span></div>
        <h1>Your food is ready</h1>
        <p>Order #{{ readyNo }} is on its way to Table {{ info.table }}.<br />Your waiter is bringing it.</p>
      </div>
      <button class="btn" @click="readyNo = 0; go(allowed.orders ? 'orders' : '')">Great</button>
    </section>

    <OptionsSheet v-if="optionsFor && !page" :item="optionsFor" :groups="info.modifier_groups || []" :show-mark="mixedMenu" @add="addWithOptions" @close="optionsFor = null" />

    <Modal v-if="zoom && !page" :title="zoom.name" @close="zoom = null">
      <div class="stack">
        <img class="bigpic" :src="zoom.image" :alt="zoom.name" />
        <b class="zprice">{{ zoom.variants?.length ? 'from ' : '' }}{{ rupees(fromPrice(zoom)) }}{{ zoom.sold_by === 'weight' ? ' / kg' : '' }}</b>
        <p v-if="zoom.description" class="muted">{{ zoom.description }}</p>
      </div>
      <template v-if="canPick && !sess?.checkout && zoom.sold_by !== 'weight'" #footer>
        <button class="btn btn-block" @click="tapAdd(zoom); zoom = null">Add</button>
      </template>
    </Modal>
  </template>
</template>

<style scoped>
.mid { text-align: center; }
small { display: block; font-size: 13px; }

/* opening */
.splash { min-height: 100dvh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 18px; padding: 24px; text-align: center; background: var(--c-deep); color: var(--c-on-deep); }
.splash b { font-family: var(--qr-title); font-size: 26px; letter-spacing: -.02em; }
.splash i { width: 120px; height: 5px; border-radius: 5px; background: linear-gradient(90deg, var(--c-bright) 40%, color-mix(in srgb, var(--c-on-deep) 20%, transparent) 40%) 0 0 / 250% 100%; animation: load 1.3s ease-in-out infinite alternate; }
@keyframes load { from { background-position: 100% 0; } to { background-position: 0 0; } }

/* the menu */
.menu { --w: 1100px; min-height: 100dvh; }
.topbar { position: sticky; top: 0; z-index: 30; background: var(--c-deep); }
.row1 { max-width: var(--w); min-height: 82px; margin: 0 auto; padding: calc(12px + env(safe-area-inset-top)) 20px 12px; display: flex; align-items: center; gap: 12px; color: var(--c-on-deep); }
.brand h1 { font-size: 20px; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.brand p { margin-top: 2px; font-size: 13px; color: var(--c-on-deep-muted); }
.search { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; height: 50px; padding: 0 16px; border-radius: 16px; background: var(--c-surface); color: var(--c-text-muted); }
.search:focus-within { box-shadow: 0 0 0 3px var(--c-bright); }
.search input { flex: 1; min-width: 0; height: 100%; padding: 0; border: 0; outline: 0; background: transparent; font-size: 16px; color: var(--c-text); }
.search input::placeholder { color: var(--c-text-muted); }
.search input::-webkit-search-cancel-button { display: none; }
.tabs { background: var(--c-bg); border-radius: 28px 28px 0 0; }
.tabs nav, .found { position: relative; max-width: var(--w); margin: 0 auto; padding: 18px 20px 10px; display: flex; align-items: center; gap: 8px; overflow-x: auto; scrollbar-width: none; }
.tabs nav::-webkit-scrollbar { display: none; }
.found .grow { text-align: right; }
.chip { flex-shrink: 0; min-height: 44px; padding: 0 16px; display: inline-flex; align-items: center; gap: 8px; border-radius: 99px; border: 1px solid var(--c-border-strong); background: var(--c-surface); font-weight: 600; font-size: 14px; white-space: nowrap; cursor: pointer; transition: background .2s, color .2s; }
.chip.on { background: var(--c-deep); border-color: var(--c-deep); color: var(--c-on-deep); }
:global([data-theme='dark'] .chip.on) { border-color: var(--c-bright) !important; }
.chip.off { opacity: .55; }

.list { max-width: var(--w); margin: 0 auto; padding: 4px 20px calc(120px + env(safe-area-inset-bottom)); display: flex; flex-direction: column; gap: 18px; }
.strip { width: 100%; padding: 14px 16px; display: flex; align-items: center; gap: 14px; text-align: left; border: 0; }
button.strip { cursor: pointer; }
.strip b { display: block; line-height: 1.3; }
.strip svg { flex-shrink: 0; }
.group { scroll-margin-top: 166px; }
.group h2 { padding: 2px 0 12px; }
.rows { display: grid; gap: 14px; }
.none { padding: 20px; display: flex; flex-direction: column; gap: 6px; }
.none .btn { margin-top: 10px; }

.cartbar { position: fixed; left: 16px; right: 16px; bottom: calc(18px + env(safe-area-inset-bottom)); max-width: 520px; margin: 0 auto; z-index: 40; min-height: 60px; padding: 0 20px; display: flex; align-items: center; gap: 12px; border: 0; border-radius: 18px; background: var(--c-deep); color: var(--c-on-deep); font-weight: 600; font-size: 16px; text-align: left; cursor: pointer; box-shadow: 0 10px 28px var(--c-shadow), 0 0 0 1px color-mix(in srgb, var(--c-on-deep) 12%, transparent); animation: rise .3s var(--qr-ease); }
.cartbar .n { min-width: 28px; height: 28px; padding: 0 7px; display: grid; place-items: center; border-radius: 9px; background: var(--c-bright); color: var(--c-on-bright); font-weight: 700; }
@keyframes rise { from { transform: translateY(30px); opacity: 0; } }

/* pages */
.hero { display: flex; justify-content: center; padding: 16px 0; border-radius: 24px; background: var(--c-tint); }
#app h2.big { font-size: 27px; overflow-wrap: anywhere; }
.pinbox { display: flex; flex-direction: column; align-items: center; padding: 16px; text-align: center; }
.pinbox strong { font-family: var(--qr-title); font-size: 44px; line-height: 1.3; letter-spacing: .16em; margin-right: -.16em; }
.pinrow { display: flex; align-items: center; gap: 12px; padding: 12px 18px; }
.pinrow strong { font-family: var(--qr-title); font-size: 26px; letter-spacing: .12em; margin-right: -.12em; }
#app .pinin { min-height: 64px; font-family: var(--qr-title); font-size: 28px; font-weight: 800; text-align: center; letter-spacing: .5em; padding-left: calc(16px + .5em); }
.cooking { display: flex; align-items: center; gap: 12px; padding: 16px 20px; }
#app .cooking h2 { font-size: 24px; margin-top: 3px; }
.sofar { padding: 16px 18px; }
.sofar .big { font-size: 18px; font-weight: 700; }
.facts { padding: 16px 18px; display: flex; flex-direction: column; gap: 8px; }
.facts b { overflow-wrap: anywhere; text-align: right; }
.bill { padding: 18px; }
.bh { display: flex; flex-direction: column; text-align: center; padding-bottom: 10px; }
.bh b { font-family: var(--qr-title); font-size: 20px; }
.bill ul { list-style: none; margin: 0 0 10px; padding: 8px 0; border: dashed var(--c-border-strong); border-width: 1px 0; }
.bill li { display: flex; gap: 10px; padding: 6px 0; }
.upi { display: flex; align-items: center; gap: 14px; padding: 14px; }
.how { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
.how li { display: flex; align-items: center; gap: 16px; padding: 14px 16px; }
.how .ibox { font-size: 18px; }

/* short screens (a phone browser with its bars): the name box matters more than the picture */
@media (max-height: 740px) { .hero { display: none; } }

/* the food is ready */
.ring { position: fixed; inset: 0; z-index: 70; display: flex; flex-direction: column; align-items: center; padding: 28px 20px calc(28px + env(safe-area-inset-bottom)); background: var(--c-deep); color: var(--c-on-deep); animation: pop .3s var(--qr-ease); overflow-y: auto; }
@keyframes pop { from { opacity: 0; transform: scale(.97); } }
.ring .mid { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 18px; }
.plate { position: relative; }
.plate > span:last-child { position: absolute; right: 2px; bottom: 2px; width: 64px; height: 64px; border-radius: 22px; display: grid; place-items: center; background: var(--c-paper); color: var(--c-deep); animation: bell 1.1s ease-in-out 3; }
@keyframes bell { 20% { transform: rotate(-12deg); } 40% { transform: rotate(10deg); } 60% { transform: rotate(-6deg); } 80% { transform: none; } }
#app .ring h1 { font-size: 34px; margin-top: 12px; }
.ring p { font-size: 17px; color: var(--c-on-deep-muted); }
#app .ring .btn { width: 100%; max-width: 560px; background: var(--c-paper); color: var(--c-deep); }

.bigpic { width: 100%; max-height: 56dvh; object-fit: cover; border-radius: 20px; }
.zprice { font-size: 20px; }

/* tablet and laptop: dishes in two columns */
@media (min-width: 820px) { .rows { grid-template-columns: 1fr 1fr; } .brand h1 { font-size: 24px; } }
</style>
