<script setup>
/**
 * The guest's phone: scan the table QR -> see the menu -> staff approve -> order -> watch status -> bill -> pay by UPI.
 * Security lives on the server: the table always comes from this phone's own session, never from this page.
 */
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRoute } from 'vue-router'
import QRCode from 'qrcode'
import { Search, X, ShoppingBag, ChevronUp, Users, Receipt, Hourglass, PartyPopper, UtensilsCrossed, Smartphone, HandPlatter, BadgeCheck, CircleHelp, Sun, Moon } from '@lucide/vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { setTheme } from '@shared/theme/palette.js'
import Modal from '@shared/ui/Modal.vue'
import ItemOptions from '@shared/ui/ItemOptions.vue'
import MenuItemCard from '../components/MenuItemCard.vue'
import OrderTracker from '../components/OrderTracker.vue'

const route = useRoute()
const toast = useToast()
const token = route.params.token

const info = ref(null)
const invalid = ref('')
const sess = ref(null)
const cat = ref('all')
const search = ref('')
const vegOnly = ref(false)
const lines = ref([])
const cartOpen = ref(false)
const helpOpen = ref(false)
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
  try { info.value = await get(`/qr/t/${token}`) } catch (e) { invalid.value = e.message }
}
async function loadSession() {
  try {
    sess.value = await get('/qr/session')
    if (sess.value.state === 'active' && sess.value.device === 'active') wasActive.value = true
  } catch { /* try again on the next poll */ }
}

let timer
onMounted(async () => {
  await loadInfo()
  await loadSession()
  timer = setInterval(() => { if (document.visibilityState === 'visible' && !invalid.value) loadSession() }, 4000)
})
onBeforeUnmount(() => clearInterval(timer))

const toggleTheme = () => { dark.value = !dark.value; setTheme(dark.value ? 'dark' : 'light') }

const ordering = computed(() => sess.value?.state === 'active' && sess.value?.device === 'active')
const waiting = computed(() => (sess.value && sess.value.state === 'pending') || sess.value?.device === 'pending')
const ended = computed(() => wasActive.value && sess.value?.state === 'none')
const bill = computed(() => sess.value?.bill)

// ---- menu filtering: category, search, veg only ----
const allItems = computed(() => info.value?.items || [])
const searching = computed(() => search.value.trim().length > 0)
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return allItems.value.filter((i) =>
    (searching.value || cat.value === 'all' || i.category_id === cat.value) &&
    (!vegOnly.value || i.food_type === 'veg') &&
    (!q || i.name.toLowerCase().includes(q) || (i.description || '').toLowerCase().includes(q)))
})
// "All" shows one heading per category; a single category or a search shows a plain list
const sections = computed(() => {
  if (cat.value !== 'all' || searching.value) return [{ id: 'x', name: '', items: filtered.value }]
  return (info.value?.categories || [])
    .map((c) => ({ id: c.id, name: c.name, items: filtered.value.filter((i) => i.category_id === c.id) }))
    .filter((s) => s.items.length)
})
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

const howSteps = [
  { icon: Smartphone, title: 'Start', text: 'Tap "Start ordering". A waiter confirms your table.' },
  { icon: HandPlatter, title: 'Pick dishes', text: 'Tap ADD. Choose a size or extras if it asks.' },
  { icon: BadgeCheck, title: 'Place order', text: 'Review your cart and place it. The kitchen starts cooking.' },
  { icon: Receipt, title: 'Pay', text: 'Ask for the bill here. Pay at the counter or by UPI.' },
]
</script>

<template>
  <div class="page-wrap">
    <!-- loading / error -->
    <div v-if="invalid" class="state-box">
      <CircleHelp :size="40" />
      <h2>This QR link did not work</h2>
      <p class="muted">{{ invalid }}</p>
      <p class="muted small">Please ask a waiter to help you.</p>
    </div>

    <div v-else-if="!info" class="skeleton" aria-busy="true" aria-label="Loading menu">
      <div class="sk bar" style="height: 74px" />
      <div class="sk bar" style="height: 40px" />
      <div v-for="n in 5" :key="n" class="sk row"><div class="grow"><div class="sk bar" style="width: 60%" /><div class="sk bar" style="width: 30%" /><div class="sk bar" style="width: 85%" /></div><div class="sk pic" /></div>
    </div>

    <template v-else>
      <!-- top bar -->
      <header class="topbar">
        <div class="brand">
          <h1>{{ info.outlet }}</h1>
          <span class="tablepill"><UtensilsCrossed :size="13" /> Table {{ info.table }}</span>
        </div>
        <div class="tools">
          <button class="iconbtn" aria-label="How it works" @click="helpOpen = true"><CircleHelp :size="20" /></button>
          <button class="iconbtn" :aria-label="dark ? 'Light mode' : 'Dark mode'" @click="toggleTheme"><Sun v-if="dark" :size="20" /><Moon v-else :size="20" /></button>
        </div>
      </header>

      <!-- finished -->
      <div v-if="ended" class="state-box">
        <PartyPopper :size="44" />
        <h2>Thank you!</h2>
        <p class="muted">Your payment is complete and this table's session has ended. We hope to see you again.</p>
      </div>

      <template v-else>
        <!-- status banner: always tells the guest what to do next -->
        <div v-if="waiting" class="banner">
          <Hourglass :size="20" class="spin" />
          <div><b>Waiting for the staff to approve your table</b><div class="small muted">A waiter will confirm you in a moment. You can browse the menu meanwhile.</div></div>
        </div>
        <div v-else-if="info.ordering_enabled && !ordering" class="banner welcome">
          <div class="grow"><b>Order from your phone</b><div class="small muted">No need to wait for the waiter. Browse, tap ADD and place your order.</div></div>
          <button class="btn" @click="showJoin = 'new'">Start ordering</button>
        </div>
        <div v-else-if="!info.ordering_enabled" class="banner"><CircleHelp :size="20" /><div class="small muted">Ordering from your phone is not available here. Please ask your waiter.</div></div>

        <!-- table PIN -->
        <div v-if="ordering && sess.table_pin" class="pinbox">
          <Users :size="18" />
          <div class="grow small">Friends at your table can join with this PIN</div>
          <div class="pin">{{ sess.table_pin }}</div>
        </div>

        <!-- live orders -->
        <section v-if="ordering && sess.orders?.length" class="panel">
          <h2 class="ptitle">Your orders</h2>
          <OrderTracker v-for="k in sess.orders" :key="k.no" :order="k" />
          <div v-if="sess.estimate && !bill" class="est">
            <div class="row"><span class="grow muted">Items</span><span>{{ formatINR(sess.estimate.subtotal) }}</span></div>
            <div v-if="sess.estimate.cgst" class="row small muted"><span class="grow">GST</span><span>{{ formatINR(sess.estimate.cgst + sess.estimate.sgst) }}</span></div>
            <div class="row bold"><span class="grow">Total so far (approx.)</span><span>{{ formatINR(sess.estimate.total) }}</span></div>
          </div>
        </section>

        <!-- the bill -->
        <section v-if="ordering && bill" class="panel">
          <h2 class="ptitle"><Receipt :size="18" /> Your bill</h2>
          <div v-for="l in bill.lines" :key="l.id" class="row small"><span class="grow">{{ l.weight_g ? formatWeight(l.weight_g) : l.qty + ' ×' }} {{ l.name }}<span v-if="lineExtras(l)" class="muted"> · {{ lineExtras(l) }}</span></span><span>{{ formatINR(l.unit_price * l.qty) }}</span></div>
          <hr />
          <div class="row"><span class="grow">Subtotal</span><span>{{ formatINR(bill.subtotal) }}</span></div>
          <div v-if="bill.discount" class="row"><span class="grow">Discount</span><span>-{{ formatINR(bill.discount) }}</span></div>
          <div v-if="bill.service_charge" class="row"><span class="grow">Service charge</span><span>{{ formatINR(bill.service_charge) }}</span></div>
          <template v-if="bill.document_type === 'tax_invoice'">
            <div class="row small muted"><span class="grow">CGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ formatINR(bill.cgst) }}</span></div>
            <div class="row small muted"><span class="grow">SGST {{ bill.gst_rate_bp / 200 }}%</span><span>{{ formatINR(bill.sgst) }}</span></div>
          </template>
          <div v-if="bill.round_off" class="row small muted"><span class="grow">Round off</span><span>{{ formatINR(bill.round_off) }}</span></div>
          <div class="row grand"><span class="grow">To pay</span><span>{{ formatINR(bill.total) }}</span></div>
          <template v-if="upiLink">
            <a class="btn btn-lg btn-block" :href="upiLink">Pay with a UPI app</a>
            <div class="center small muted">or scan this from another phone</div>
            <div class="center"><div class="qr" v-html="upiSvg" /></div>
            <p class="hint center">After paying, show the confirmation to the staff. Your table closes once they confirm.</p>
          </template>
          <p v-else class="muted center">Please pay at the counter. The staff will help you.</p>
        </section>
        <button v-else-if="ordering && sess.orders?.length" class="btn btn-outline btn-lg" :disabled="busy || sess.bill_requested" @click="askBill">
          <Receipt :size="18" /> {{ sess.bill_requested ? 'Bill requested. Please wait' : 'Request the bill' }}
        </button>

        <!-- menu -->
        <section class="menu">
          <h2 class="mtitle">{{ ordering ? 'Add more' : 'Menu' }}</h2>
          <div class="finder">
            <label class="search"><Search :size="18" /><input v-model="search" type="search" placeholder="Search dishes" aria-label="Search dishes" /><button v-if="search" aria-label="Clear" @click="search = ''"><X :size="16" /></button></label>
            <button v-if="hasVeg" class="vegbtn" :class="{ on: vegOnly }" :aria-pressed="vegOnly" @click="vegOnly = !vegOnly"><span class="vdot" /> Veg only</button>
          </div>
          <div class="chips" role="tablist">
            <button class="chip" :class="{ on: cat === 'all' && !searching }" @click="cat = 'all'; search = ''">All</button>
            <button v-for="c in info.categories" :key="c.id" class="chip" :class="{ on: cat === c.id && !searching }" @click="cat = c.id; search = ''">{{ c.name }}</button>
          </div>
          <p v-if="info.taxes_extra" class="hint">Prices are before GST. Tax is added on the bill.</p>

          <div v-for="s in sections" :key="s.id" class="group">
            <h3 v-if="s.name" class="ghead">{{ s.name }} <span>{{ s.items.length }}</span></h3>
            <div class="list card">
              <MenuItemCard v-for="i in s.items" :key="i.id" :item="i" :qty="qty(i.id)" :can-order="ordering" :has-options="hasOpts(i)" :show-frame="hasPhotos" :show-mark="mixedMenu"
                @add="tapAdd(i)" @inc="add(i)" @dec="dec(i)" @zoom="zoom = i" />
            </div>
          </div>
          <div v-if="!filtered.length" class="empty"><Search :size="28" /><p>No dishes found.</p><button v-if="search || vegOnly" class="btn btn-outline btn-sm" @click="search = ''; vegOnly = false">Clear filters</button></div>
        </section>

        <!-- floating cart -->
        <button v-if="ordering && count" class="cartbar" @click="cartOpen = true">
          <span class="cnt"><ShoppingBag :size="18" /> {{ count }} item{{ count === 1 ? '' : 's' }}</span>
          <span class="bold">{{ formatINR(total) }}</span>
          <span class="rev">Review <ChevronUp :size="16" /></span>
        </button>
        <button v-else-if="info.ordering_enabled && !ordering && !waiting" class="cartbar" @click="showJoin = 'pin'">
          <span class="cnt"><Users :size="18" /> Friends already started?</span><span class="rev">Enter table PIN</span>
        </button>
      </template>
    </template>

    <!-- how it works -->
    <Modal v-if="helpOpen" title="How to order" @close="helpOpen = false">
      <ol class="how">
        <li v-for="(s, n) in howSteps" :key="n"><span class="hic"><component :is="s.icon" :size="20" /></span><div><b>{{ n + 1 }}. {{ s.title }}</b><div class="muted small">{{ s.text }}</div></div></li>
      </ol>
      <p class="small muted">Stuck? Call your waiter any time.</p>
      <template #footer><button class="btn" @click="helpOpen = false">Got it</button></template>
    </Modal>

    <Modal v-if="showJoin" :title="showJoin === 'new' ? 'Start ordering' : 'Join with table PIN'" @close="showJoin = null">
      <form id="joinform" class="stack" @submit.prevent="join">
        <label v-if="showJoin === 'new'" class="field"><span class="label">Your name (optional)</span><input class="input" v-model="guest" maxlength="40" placeholder="So the waiter knows who you are" /></label>
        <label v-else class="field"><span class="label">Table PIN</span><input class="input pininput" v-model="pin" inputmode="numeric" maxlength="4" required autofocus placeholder="••••" /></label>
        <p v-if="showJoin === 'new'" class="hint">A waiter will confirm your table before you can order.</p>
        <button v-if="showJoin === 'new'" type="button" class="btn btn-ghost btn-sm" @click="showJoin = 'pin'">My friends already started. I have the table PIN</button>
      </form>
      <template #footer><button class="btn btn-outline" @click="showJoin = null">Cancel</button><button class="btn" form="joinform" :disabled="busy">Continue</button></template>
    </Modal>

    <Modal v-if="zoom" :title="zoom.name" @close="zoom = null">
      <div class="stack">
        <img class="bigpic" :src="zoom.image" :alt="zoom.name" />
        <p v-if="zoom.description" class="muted">{{ zoom.description }}</p>
        <div class="bold">{{ zoom.variants?.length ? 'from ' : '' }}{{ formatINR(fromPrice(zoom)) }}</div>
      </div>
      <template v-if="ordering && zoom.sold_by !== 'weight'" #footer>
        <button class="btn btn-outline" @click="zoom = null">Close</button>
        <button class="btn grow" @click="tapAdd(zoom); zoom = null">Add</button>
      </template>
    </Modal>

    <ItemOptions v-if="optionsFor" :item="optionsFor" :groups="info.modifier_groups || []" @add="addWithOptions" @close="optionsFor = null" />

    <Modal v-if="cartOpen" title="Your order" @close="cartOpen = false">
      <div class="stack">
        <div v-for="l in lines" :key="l.key" class="cline"><span class="grow">{{ l.name }}<span v-if="lineExtras(l)" class="muted small"><br />{{ lineExtras(l) }}</span></span>
          <div class="mini"><button aria-label="Remove one" @click="dec(l)">−</button><b>{{ l.qty }}</b><button aria-label="Add one more" @click="inc(l)">+</button></div>
          <span class="amt">{{ formatINR(l.qty * l.price) }}</span></div>
        <div class="row bold"><span class="grow">Total (before tax)</span><span>{{ formatINR(total) }}</span></div>
        <p class="hint">The staff confirm your order, then it goes to the kitchen.</p>
      </div>
      <template #footer><button class="btn btn-outline" @click="cartOpen = false">Back</button><button class="btn" :disabled="busy" @click="order">Place order · {{ formatINR(total) }}</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.page-wrap { max-width: 560px; margin: 0 auto; padding: 0 14px 120px; display: flex; flex-direction: column; gap: 14px; }
.center { text-align: center; }
.grow { flex: 1; min-width: 0; }
hr { border: 0; border-top: 1px dashed var(--c-border-strong); width: 100%; margin: 2px 0; }

.topbar { position: sticky; top: 0; z-index: 30; margin: 0 -14px; padding: 12px 14px; background: var(--c-bg); border-bottom: 1px solid var(--c-border); display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.brand { min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.brand h1 { font-size: 20px; font-weight: 800; letter-spacing: -.3px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tablepill { align-self: flex-start; display: inline-flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 700; padding: 3px 10px; border-radius: 999px; background: var(--c-active); color: var(--c-on-active); }
.tools { display: flex; gap: 6px; }
.iconbtn { width: 40px; height: 40px; border-radius: 12px; border: 1px solid var(--c-border-strong); background: var(--c-surface); display: grid; place-items: center; cursor: pointer; }

.state-box { margin: 56px auto 0; display: flex; flex-direction: column; align-items: center; gap: 10px; text-align: center; padding: 28px 18px; background: var(--c-surface); border: 1px solid var(--c-border); border-radius: 18px; }

.banner { display: flex; align-items: center; gap: 12px; padding: 14px; border: 1px solid var(--c-border-strong); border-radius: 16px; background: var(--c-surface); }
.banner.welcome { background: var(--c-surface-alt); border-style: dashed; }
.spin { animation: spin 3s linear infinite; flex-shrink: 0; }
@keyframes spin { to { transform: rotate(360deg); } }

.pinbox { display: flex; align-items: center; gap: 10px; padding: 12px 14px; border: 1px solid var(--c-border); border-radius: 16px; background: var(--c-surface); }
.pin { font-size: 24px; font-weight: 800; letter-spacing: 6px; }
.pininput { font-size: 24px; text-align: center; letter-spacing: 8px; }

.panel { display: flex; flex-direction: column; gap: 12px; padding: 16px; background: var(--c-surface); border: 1px solid var(--c-border); border-radius: 18px; box-shadow: 0 1px 2px var(--c-shadow); }
.ptitle { display: flex; align-items: center; gap: 6px; font-size: 17px; }
.est { border-top: 1px dashed var(--c-border-strong); padding-top: 10px; display: flex; flex-direction: column; gap: 3px; }
.grand { font-size: 20px; font-weight: 800; }
.qr { width: 170px; height: 170px; padding: 8px; background: var(--c-paper); color: var(--c-paper-ink); border-radius: 8px; box-sizing: content-box; }
.qr :deep(svg) { width: 100%; height: 100%; display: block; }

.menu { display: flex; flex-direction: column; gap: 12px; }
.mtitle { font-size: 22px; font-weight: 800; letter-spacing: -.3px; }
.finder { display: flex; gap: 8px; }
.search { flex: 1; min-width: 0; display: flex; align-items: center; gap: 8px; padding: 0 12px; min-height: 44px; border: 1px solid var(--c-border-strong); border-radius: 12px; background: var(--c-surface); }
.search:focus-within { border-color: var(--c-primary); box-shadow: 0 0 0 3px var(--c-hover); }
.search input { flex: 1; min-width: 0; border: 0; outline: 0; background: transparent; font-size: 16px; }
.search button { border: 0; background: transparent; display: grid; place-items: center; cursor: pointer; padding: 4px; }
.vegbtn { display: inline-flex; align-items: center; gap: 5px; padding: 0 12px; min-height: 44px; border: 1px solid var(--c-border-strong); border-radius: 12px; background: var(--c-surface); font-weight: 600; font-size: 13px; cursor: pointer; white-space: nowrap; }
.vdot { width: 14px; height: 14px; border: 1.5px solid var(--c-veg-mark); border-radius: 3px; position: relative; }
.vdot::after { content: ''; position: absolute; inset: 2.5px; border-radius: 50%; background: var(--c-veg-mark); }
.vegbtn.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }

.chips { position: sticky; top: 68px; z-index: 20; margin: 0 -14px; padding: 8px 14px; background: var(--c-bg); display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; }
.chips::-webkit-scrollbar { display: none; }
.chip { padding: 7px 16px; border-radius: 999px; white-space: nowrap; cursor: pointer; font-weight: 600; min-height: 38px; background: var(--c-surface); border: 1px solid var(--c-border-strong); }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.group { display: flex; flex-direction: column; gap: 8px; }
.ghead { font-size: 17px; font-weight: 800; display: flex; align-items: center; gap: 8px; }
.ghead span { font-size: 12px; font-weight: 600; color: var(--c-text-muted); background: var(--c-secondary); border-radius: 999px; padding: 1px 8px; }
.list { overflow: hidden; }
.empty { display: flex; flex-direction: column; align-items: center; gap: 10px; }
.bigpic { width: 100%; max-height: 60dvh; object-fit: cover; border-radius: 12px; }

.cartbar {
  position: fixed; left: 14px; right: 14px; bottom: calc(12px + env(safe-area-inset-bottom)); max-width: 532px; margin: 0 auto; z-index: 40;
  display: flex; justify-content: space-between; align-items: center; gap: 10px; min-height: 56px; padding: 0 18px; border-radius: 16px; border: 0;
  cursor: pointer; font-weight: 600; background: var(--c-primary); color: var(--c-on-primary); box-shadow: 0 8px 28px var(--c-shadow);
  animation: rise .25s ease-out;
}
.cnt, .rev { display: inline-flex; align-items: center; gap: 6px; }
@keyframes rise { from { transform: translateY(20px); opacity: 0; } }

.how { list-style: none; margin: 0 0 12px; padding: 0; display: flex; flex-direction: column; gap: 14px; }
.how li { display: flex; gap: 12px; align-items: flex-start; }
.hic { width: 40px; height: 40px; border-radius: 12px; background: var(--c-secondary); display: grid; place-items: center; flex-shrink: 0; }

.cline { display: flex; align-items: center; gap: 10px; }
.mini { display: flex; align-items: center; gap: 4px; border: 1px solid var(--c-border-strong); border-radius: 10px; }
.mini button { width: 34px; height: 34px; border: 0; background: transparent; font-size: 18px; cursor: pointer; }
.mini b { min-width: 18px; text-align: center; }
.amt { min-width: 70px; text-align: right; font-weight: 600; }

.skeleton { padding-top: 14px; display: flex; flex-direction: column; gap: 14px; }
.sk { background: var(--c-secondary); border-radius: 10px; animation: shimmer 1.3s ease-in-out infinite alternate; }
.sk.bar { height: 14px; margin: 8px 0; }
.sk.row { display: flex; gap: 14px; background: transparent; padding: 8px 0; }
.sk.pic { width: 116px; height: 116px; border-radius: 16px; }
@keyframes shimmer { to { opacity: .45; } }
@media (prefers-reduced-motion: reduce) { .sk, .spin, .cartbar { animation: none; } }
</style>
