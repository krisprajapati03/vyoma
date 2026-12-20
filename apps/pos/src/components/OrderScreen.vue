<script setup>
/**
 * Taking orders, shared by the POS (cashier) and Waiter panels.
 * STEP 1: choose a table (or Takeaway / Delivery).  STEP 2: only then the menu and the order appear.
 * The menu is not even requested from the server until a table is chosen.
 */
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useCart } from '@/stores/cart'
import { onLive } from '@/stores/live'
import { useShift } from '@/stores/shift'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise } from '@shared/api/money'
import { formatWeight, lineQty } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { getPrintSettings, printKot, printCancel } from '@shared/print/agent'
import Modal from '@shared/ui/Modal.vue'
import ItemOptions from '@shared/ui/ItemOptions.vue'
import PayModal from './PayModal.vue'
import CancelSlip80mm from '@shared/ui/CancelSlip80mm.vue'
import BillPreview80mm from '@shared/ui/BillPreview80mm.vue'
import Icon from '@/components/Icon.vue'
import CameraScan from '@shared/ui/CameraScan.vue'
import { listenForScans, beep } from '@/scanner'

const props = defineProps({ mode: { type: String, default: 'pos' } }) // 'pos' | 'waiter'

const auth = useAuth()
const cart = useCart()
const toast = useToast()
const shift = useShift()

const setup = ref(null)
const areas = ref([])
const tables = ref([])
const active = ref([])          // running orders of the outlet
const menu = ref(null)
const running = ref(null)       // the order already sent for the chosen table
const loading = ref(true)
const tab = ref('tables')       // tables | takeaway | delivery
const areaFilter = ref('all')
const category = ref('all')
const search = ref('')
const searchFocus = ref(false)

// category chips: on desktop scroll with mouse drag or wheel (touch scrolls natively)
let chipDrag = null
let chipMoved = false
function chipDown(e) {
  if (e.pointerType !== 'mouse' || e.button !== 0) return
  chipDrag = { x: e.clientX, left: e.currentTarget.scrollLeft }
  chipMoved = false
}
function chipMove(e) {
  if (!chipDrag) return
  const dx = e.clientX - chipDrag.x
  if (Math.abs(dx) > 4) chipMoved = true
  if (chipMoved) e.currentTarget.scrollLeft = chipDrag.left - dx
}
function chipUp() { chipDrag = null }
function chipClick(e) {
  if (chipMoved) { e.stopPropagation(); e.preventDefault(); chipMoved = false } // a drag is not a click
}
function chipWheel(e) {
  const el = e.currentTarget
  if (el.scrollWidth <= el.clientWidth || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return
  e.preventDefault()
  el.scrollLeft += e.deltaY
}
const cartOpen = ref(false)
const busy = ref(false)
const showPay = ref(false)
const payOrder = ref(null)      // the order being paid (kept even after it is paid, so the receipt stays on screen)
const picker = ref(null)        // 'move' | 'merge'
const now = ref(Date.now())

const canBill = computed(() => props.mode === 'pos' && auth.can('bill.generate'))
// Admin setting (Outlet settings > Takeaway): takeaway is billed directly, no KOT to the kitchen
const direct = computed(() => !!auth.me?.takeaway_direct && c.value?.type === 'takeaway')
const c = computed(() => cart.cart)
const isTable = computed(() => !!c.value?.tableId)

// ---------------------------------------------------------------- loading
async function loadFloor() {
  try {
    ;[tables.value, active.value] = await Promise.all([api('/tables'), api('/orders/active')])
    if (c.value) await loadRunning()
  } catch { /* keep what we have; the next event refreshes it */ }
}
async function loadRunning() {
  const k = c.value
  if (!k) return
  try {
    if (k.tableId) running.value = (await api(`/tables/${k.tableId}/order`)).order
    else if (k.orderId) running.value = await api(`/orders/${k.orderId}`)
    else running.value = null
    if (running.value && ['paid', 'cancelled'].includes(running.value.status)) running.value = null
  } catch { running.value = null }
}

const offs = []
let tick
let debounce
let stopScan = () => {}
onMounted(async () => {
  stopScan = listenForScans(onBarcode, scanReady)
  auth.loadMe().catch(() => {}) // picks up admin switches (like direct takeaway billing) without a new login
  try {
    setup.value = await api('/setup/status')
    if (setup.value.ready_for_orders) {
      areas.value = await api('/areas')
      await loadFloor()
    }
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
  const reload = () => { clearTimeout(debounce); debounce = setTimeout(loadFloor, 250) }
  for (const t of ['table.updated', 'kot.updated', 'resync']) offs.push(onLive(t, reload))
  tick = setInterval(() => { now.value = Date.now() }, 30000)
})
onBeforeUnmount(() => { stopScan(); offs.forEach((f) => f()); clearInterval(tick); clearTimeout(debounce); clearTimeout(searchTimer) })

// ---------------------------------------------------------------- step 1
const activeByTable = computed(() => Object.fromEntries(active.value.filter((a) => a.table_id).map((a) => [a.table_id, a])))
const visibleTables = computed(() => tables.value.filter((t) => areaFilter.value === 'all' || t.area_id === areaFilter.value))
const takeaways = computed(() => active.value.filter((a) => a.order_type === (tab.value === 'takeaway' ? 'takeaway' : 'delivery')))
const mins = (iso) => Math.max(0, Math.round((now.value - new Date(iso).getTime()) / 60000))
const ago = (iso) => { const m = mins(iso); return m >= 60 ? Math.floor(m / 60) + 'h ' + (m % 60) + 'm' : m + ' min' }

// What colour a table card gets (colours live in shared/theme/palette.js)
//   blank = free, running = order open and nothing cooking, kot = kitchen is cooking,
//   attention = a KOT is ready to serve or a QR order waits for approval, printed = bill printed / requested
function stateOf(t) {
  const a = activeByTable.value[t.id]
  if (!a) return t.status === 'blocked' ? 'blocked' : 'blank'
  if (a.status === 'billed' || a.bill_requested || t.status === 'bill_requested') return 'printed'
  if (a.ready_kots || a.pending_qr) return 'attention'
  if (a.cooking_kots) return 'kot'
  return 'running'
}
const flagOf = (a, st) => ({
  printed: 'BILL', kot: 'COOKING', running: 'RUNNING',
  attention: a.ready_kots ? 'READY TO SERVE' : 'QR ORDER WAITING',
}[st])
const legend = [['blank', 'Blank'], ['running', 'Running'], ['kot', 'KOT cooking'], ['attention', 'Ready / QR waiting'], ['printed', 'Bill printed']]

// tables grouped by section (A/C, Non A/C, Bar ...)
const sections = computed(() => {
  const list = visibleTables.value
  if (!areas.value.length) return [{ id: 'all', name: '', tables: list }]
  const out = areas.value.map((a) => ({ id: a.id, name: a.name, tables: list.filter((t) => t.area_id === a.id) })).filter((s) => s.tables.length)
  const loose = list.filter((t) => !areas.value.some((a) => a.id === t.area_id))
  if (loose.length) out.push({ id: 'none', name: out.length ? 'Other tables' : '', tables: loose })
  return out
})

// quick actions on a table card: view the order, print the bill
const quick = ref(null)         // order shown in the quick-view window
const receipt = ref(null)       // a bill being shown for printing
async function viewOrder(a) {
  try { quick.value = await api(`/orders/${a.order_id}`) } catch (e) { toast.error(e.message) }
}
async function openFromQuick() {
  const q = quick.value
  quick.value = null
  if (q.table_id) cart.select({ type: 'dine_in', tableId: q.table_id, label: `Table ${q.table_name}` })
  else cart.select({ type: q.order_type, orderId: q.id, label: q.label })
  await enter()
}
// an existing bill is only re-shown (keeps its discount); a new one is made when there is none yet
async function printBillOf(a) {
  try {
    receipt.value = a.bill_id ? await api(`/bills/${a.bill_id}?reprint=1`) : await api(`/orders/${a.order_id}/bill`, { method: 'POST', body: {} })
    quick.value = null
    loadFloor()
  } catch (e) { toast.error(e.message) }
}

// Collect cash right from the printed bill: the bill stays as it is, the cashier only takes the cash.
// (UPI / card / split / discount still go through "Open order" -> Bill & pay.)
const cashGiven = ref('')       // cash handed over, only to show the change
const cashBusy = ref(false)
const unpaidReceipt = computed(() => canBill.value && receipt.value?.bill?.status === 'unpaid')
const cashChange = computed(() => (cashGiven.value === '' || !receipt.value ? null : toPaise(cashGiven.value) - receipt.value.bill.grand_total))
watch(receipt, async (r) => {
  cashGiven.value = ''
  if (r?.bill?.status === 'unpaid' && !shift.loaded) { try { await shift.load() } catch { /* the server refuses without a shift */ } }
})
async function collectCash() {
  const b = receipt.value.bill
  cashBusy.value = true
  try {
    receipt.value = await api(`/bills/${b.id}/pay`, {
      method: 'POST',
      body: { expected_total: b.grand_total, payments: [{ method: 'cash', amount: b.grand_total, reference: '' }] },
    })
    toast.ok('Cash received')
    loadFloor()
  } catch (e) {
    toast.error(e.message)
    if (/shift/i.test(e.message)) shift.load()
  } finally { cashBusy.value = false }
}

// Bill No search (cashier)
const billQ = ref('')
const billHits = ref([])
let searchTimer
watch(billQ, (v) => {
  clearTimeout(searchTimer)
  if (!v.trim()) { billHits.value = []; return }
  searchTimer = setTimeout(async () => {
    try { billHits.value = await api('/bills/find?q=' + encodeURIComponent(v.trim())) } catch { billHits.value = [] }
  }, 300)
})
async function openBill(b) {
  try { receipt.value = await api(`/bills/${b.id}?reprint=1`); billQ.value = ''; billHits.value = [] } catch (e) { toast.error(e.message) }
}

// "New Order": pick where it is for
const newOrder = ref(false)
const freeNow = computed(() => tables.value.filter((t) => !activeByTable.value[t.id] && t.status !== 'blocked'))
async function startNew(kind, t) {
  newOrder.value = false
  if (kind === 'table') await pickTable(t)
  else await newNonTable(kind)
}

async function pickTable(t) {
  cart.select({ type: 'dine_in', tableId: t.id, label: `Table ${t.name}` })
  await enter()
}
async function pickOrder(a) {
  cart.select({ type: a.order_type, orderId: a.order_id, label: a.label })
  await enter()
}
async function newNonTable(type) {
  cart.select({ type, label: type === 'takeaway' ? 'New takeaway' : 'New delivery' })
  await enter()
}
async function enter() {
  category.value = 'all'; search.value = ''; cartOpen.value = false; running.value = null
  if (!menu.value) {
    try { menu.value = await api('/menu') } catch (e) { toast.error(e.message) }
  }
  await loadRunning()
}
function back() { cart.leave(); running.value = null; loadFloor() }

// ---------------------------------------------------------------- step 2
const items = computed(() => {
  if (!menu.value) return []
  const q = search.value.trim().toLowerCase()
  return menu.value.items.filter((i) => (category.value === 'all' || i.category_id === category.value) && (!q || i.name.toLowerCase().includes(q)))
})
const qtyOf = (id) => c.value?.lines.filter((l) => l.itemId === id).reduce((n, l) => n + l.qty, 0) || 0
const statusText = { new: 'Sent', preparing: 'Cooking', ready: 'Ready', served: 'Served', pending_approval: 'Waiting for approval', cancelled: 'Cancelled' }
const noteOpen = ref(null)

// items sold by weight: the cashier gives a weight (100 g, 250 g ...) or an amount (Rs 100 worth)
const weigh = ref(null)
// items with sizes (Half / Full) or add-ons open a picker first
const optionsFor = ref(null)
function pickItem(i) {
  if (i.sold_by === 'weight') weigh.value = { item: i, mode: 'weight', grams: '250', amount: '' }
  else if (i.variants?.length || i.group_ids?.length) optionsFor.value = i
  else cart.add(i)
}
function addWithOptions(o) { cart.add(optionsFor.value, o); optionsFor.value = null }

// ---------------------------------------------------------------- barcode scanner (kirana shops with the barcode plan)
// The server only sends barcodes, and features.barcode_scan, to a kirana brand whose plan includes it.
const scanOn = computed(() => !!auth.me?.features?.barcode_scan)
const camera = ref(false)       // the camera scan window
const barcodeItems = computed(() => new Map((menu.value?.items || []).filter((i) => i.barcode).map((i) => [i.barcode, i])))
// no scan while a pop-up (size picker, weight, payment, receipt ...) is open: it would land behind it
const scanReady = () => scanOn.value && !weigh.value && !optionsFor.value && !showPay.value && !cancelAsk.value
  && !receipt.value && !quick.value && !newOrder.value && !picker.value && !slip.value
function onBarcode(code) {
  if (!c.value) { beep(false); toast.error('Choose a table or takeaway first, then scan'); return }
  if (!menu.value) { beep(false); toast.error('The menu is still loading, scan again'); return }
  const item = barcodeItems.value.get(code)
  if (!item) { beep(false); toast.error(`Barcode ${code} is not on any item`); return }
  if (!item.available) { beep(false); toast.error(`${item.name} is sold out`); return }
  beep(true)
  pickItem(item) // same rules as a tap: weight and size/add-on items open their window, the rest go straight in
  if (weigh.value || optionsFor.value) camera.value = false // its window needs the screen; scan again after
  else toast.ok(`${item.name} × ${qtyOf(item.id)}`)
}
const fromPrice = (i) => (i.variants?.length ? Math.min(...i.variants.map((v) => v.price)) : i.price)
const weighGrams = computed(() => {
  const w = weigh.value
  if (!w) return 0
  return w.mode === 'weight' ? Math.round(Number(w.grams) || 0) : Math.round(((Number(w.amount) || 0) * 100 * 1000) / w.item.price)
})
const weighAmount = computed(() => {
  const w = weigh.value
  if (!w) return 0
  return w.mode === 'weight' ? Math.round((w.item.price * (Number(w.grams) || 0)) / 1000) : Math.round((Number(w.amount) || 0) * 100)
})
const weighOk = computed(() => weighGrams.value >= 10 && weighGrams.value <= 50000 && weighAmount.value >= 500)
function confirmWeigh() {
  const w = weigh.value
  cart.addWeighed(w.item, w.mode === 'weight' ? { weightG: Math.round(Number(w.grams)) } : { amount: Math.round(Number(w.amount) * 100) })
  weigh.value = null
}
const weighLabel = (l) => (l.weightG ? formatWeight(l.weightG) : `₹${l.amountReq / 100} ≈ ${formatWeight(Math.round((l.amountReq * 1000) / l.ratePerKg))}`)

async function sendKot(thenPay = false) {
  const k = c.value
  if (!k || !k.lines.length) return
  busy.value = true
  try {
    const body = { items: k.lines.map((l) => ({ item_id: l.itemId, qty: l.qty, note: l.note, ...(l.variantId ? { variant_id: l.variantId } : {}), ...(l.modifierIds?.length ? { modifier_ids: l.modifierIds } : {}), ...(l.weightG ? { weight_g: l.weightG } : {}), ...(l.amountReq ? { amount: l.amountReq } : {}) })) }
    if (k.tableId) body.table_id = k.tableId
    else { body.order_type = k.type; if (k.orderId) body.order_id = k.orderId }
    const ov = await api('/orders/send', { method: 'POST', body })
    const wasNew = !k.tableId && !k.orderId
    cart.sent()
    if (wasNew) cart.select({ type: ov.order_type, orderId: ov.id, label: ov.label })
    running.value = ov
    cartOpen.value = false
    autoPrintKot(ov)
    if (thenPay === true && canBill.value) { payOrder.value = ov.id; showPay.value = true }
    else toast.ok(direct.value ? 'Order saved' : 'Sent to the kitchen')
    loadFloor()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

// thermal KOT: only when this device is set to print KOTs (Print settings) and the order really goes to the kitchen
async function autoPrintKot(ov) {
  const s = getPrintSettings()
  if (!s.enabled || !s.autoPrintKot || direct.value || !ov.kots?.length) return
  const r = await printKot(ov.kots[ov.kots.length - 1], { label: ov.label, outletName: auth.outlet?.name || '', orderType: ov.order_type })
  if (!r.ok) toast.error('KOT was sent, but it did not print: ' + r.error)
}

async function serve(kot) {
  try { await api(`/kots/${kot.id}/status`, { method: 'PUT', body: { status: 'served' } }); await loadRunning() }
  catch (e) { toast.error(e.message) }
}
async function requestBill() {
  try { await api(`/orders/${running.value.id}/request-bill`, { method: 'POST' }); toast.ok('Cashier has been told'); loadFloor() }
  catch (e) { toast.error(e.message) }
}

// move / merge
const freeTables = computed(() => tables.value.filter((t) => t.status === 'free' && t.id !== c.value?.tableId))
const otherRunning = computed(() => active.value.filter((a) => a.table_id && a.order_id !== running.value?.id))
async function doMove(t) {
  try {
    const ov = await api(`/orders/${running.value.id}/move`, { method: 'POST', body: { table_id: t.id } })
    picker.value = null
    cart.leave()
    cart.select({ type: 'dine_in', tableId: t.id, label: `Table ${t.name}` })
    running.value = ov
    toast.ok(`Moved to table ${t.name}`)
    loadFloor()
  } catch (e) { toast.error(e.message) }
}
async function doMerge(a) {
  try {
    running.value = await api(`/orders/${running.value.id}/merge`, { method: 'POST', body: { from_order_id: a.order_id } })
    picker.value = null
    toast.ok('Tables merged')
    loadFloor()
  } catch (e) { toast.error(e.message) }
}

function paid() { showPay.value = false; running.value = null; cart.leave(); loadFloor() }

// ---------------------------------------------------------------- cancel a KOT / the whole order
// Cashier (order.cancel): any KOT that is not served yet, or the whole unpaid order.
// Waiter: only a KOT the kitchen has not started. The server decides; the buttons only follow the same rule.
const canCancelAny = computed(() => auth.can('order.cancel'))
const canCancelKot = (k) => ['new', 'preparing', 'ready'].includes(k.status) && (canCancelAny.value || k.status === 'new')
const cancelAsk = ref(null)     // { kind: 'kot'|'order', kot?, reason }
const slip = ref(null)          // the cancel slip to print
const slipEndsOrder = ref(false)
const reasons = ['Customer changed mind', 'Wrong item punched', 'Wrong table', 'Item not available', 'Customer left']

// Brand switch (brands.quick_cancel, on for Galav): a Cancel button straight on the table card
const quickCancel = computed(() => !!auth.me?.quick_cancel && canCancelAny.value)
function askCancel(kind, kot, order) { cancelAsk.value = { kind, kot, order, reason: '' } }
// the bill is printed but not paid yet: close the preview and ask for the reason
function cancelFromBill() {
  const d = receipt.value
  receipt.value = null
  askCancel('order', null, { id: d.order_id, label: d.table_name ? `Table ${d.table_name}` : 'this order' })
}
async function doCancel() {
  const a = cancelAsk.value
  busy.value = true
  try {
    const url = a.kind === 'kot' ? `/kots/${a.kot.id}/cancel` : `/orders/${a.order.id}/cancel`
    const ov = await api(url, { method: 'POST', body: { reason: a.reason.trim() } })
    cancelAsk.value = null
    if (a.kind === 'order') { // whole order: cancelled directly, no slip is shown or printed
      running.value = null
      cart.leave()
      toast.ok('Order cancelled, the kitchen is told')
      loadFloor()
      return
    }
    slip.value = ov.cancel_slip
    if (getPrintSettings().autoPrintKot && ov.cancel_slip) printCancel(ov.cancel_slip).then((r) => { if (!r.ok && !r.skipped) toast.error('Cancel slip did not print: ' + r.error) })
    slipEndsOrder.value = ov.status === 'cancelled'
    running.value = slipEndsOrder.value ? null : ov
    toast.ok(a.kind === 'kot' ? 'KOT cancelled, the kitchen is told' : 'Order cancelled, the kitchen is told')
    loadFloor()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
function slipClosed() {
  slip.value = null
  if (slipEndsOrder.value) { cart.leave(); running.value = null; loadFloor() } // nothing left on this table: back to the table list
}
</script>

<template>
  <div class="oa">
    <p v-if="loading" class="empty">Loading</p>

    <!-- setup not finished: nobody can take orders yet -->
    <div v-else-if="!setup?.ready_for_orders" class="wrap">
      <div class="card pad stack blocked">
        <h2>Restaurant setup is not finished</h2>
        <p class="muted">Orders cannot be taken yet. Ask the owner or manager to add the menu and tables in the Admin app.</p>
        <ul class="need">
          <li :class="{ done: setup?.categories > 0 }">Menu categories</li>
          <li :class="{ done: setup?.items > 0 }">Menu items</li>
          <li v-if="setup?.needs_tables !== false" :class="{ done: setup?.tables > 0 }">Tables</li>
        </ul>
        <button class="btn btn-outline" @click="$router.go(0)">Check again</button>
      </div>
    </div>

    <!-- ============ STEP 1: choose table ============ -->
    <div v-else-if="!c" class="wrap">
      <div class="top">
        <div class="head">
          <h1>Select a table</h1>
          <span class="muted">Pick where this order is for, then add items</span>
        </div>
        <div v-if="canBill" class="bsearch">
          <input class="input" v-model="billQ" placeholder="Bill No / table / order no" aria-label="Search a bill" />
          <div v-if="billHits.length" class="hits card">
            <button v-for="b in billHits" :key="b.id" class="hit" @click="openBill(b)">
              <span class="bold">{{ b.invoice_no }}</span>
              <span class="grow muted small">{{ b.label }}</span>
              <span class="badge" :class="{ solid: b.status === 'paid' }">{{ b.status }}</span>
              <span class="bold">{{ formatINR(b.total) }}</span>
            </button>
          </div>
          <div v-else-if="billQ.trim()" class="hits card"><span class="small muted pad">No bill found</span></div>
        </div>
        <button class="btn" @click="newOrder = true">+ New Order</button>
      </div>

      <div class="seg">
        <button :class="{ on: tab === 'tables' }" @click="tab = 'tables'">Tables</button>
        <button :class="{ on: tab === 'takeaway' }" @click="tab = 'takeaway'">Takeaway</button>
        <button :class="{ on: tab === 'delivery' }" @click="tab = 'delivery'">Delivery</button>
      </div>

      <template v-if="tab === 'tables'">
        <div v-if="areas.length" class="chips">
          <button class="chip" :class="{ on: areaFilter === 'all' }" @click="areaFilter = 'all'">All</button>
          <button v-for="a in areas" :key="a.id" class="chip" :class="{ on: areaFilter === a.id }" @click="areaFilter = a.id">{{ a.name }}</button>
        </div>
        <div class="legend">
          <span v-for="[k, name] in legend" :key="k" class="lg"><i class="lgdot" :class="'st-' + k" />{{ name }}</span>
        </div>
        <section v-for="s in sections" :key="s.id" class="sect">
          <h2 v-if="s.name" class="sname">{{ s.name }}</h2>
          <div class="tgrid">
            <div v-for="t in s.tables" :key="t.id" class="tbtn" :class="'st-' + stateOf(t)" role="button" tabindex="0" @click="pickTable(t)" @keydown.enter="pickTable(t)">
              <span class="tname">{{ t.name }}</span>
              <template v-if="activeByTable[t.id]">
                <span class="bold">{{ formatINR(activeByTable[t.id].amount) }}</span>
                <span class="small">{{ activeByTable[t.id].items }} items · {{ ago(activeByTable[t.id].created_at) }}</span>
                <span class="flag">{{ flagOf(activeByTable[t.id], stateOf(t)) }}</span>
                <span class="quick">
                  <button v-if="canBill" class="qbtn" title="Print bill" aria-label="Print bill" @click.stop="printBillOf(activeByTable[t.id])">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9V3h12v6M6 18H4a1 1 0 0 1-1-1v-6a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v6a1 1 0 0 1-1 1h-2M6 14h12v7H6z" /></svg>
                  </button>
                  <button v-if="quickCancel" class="qbtn qdanger" title="Cancel order" aria-label="Cancel order" @click.stop="askCancel('order', null, { id: activeByTable[t.id].order_id, label: `Table ${t.name}` })">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9" /><path d="M9 9l6 6M15 9l-6 6" /></svg>
                  </button>
                  <button class="qbtn" title="View order" aria-label="View order" @click.stop="viewOrder(activeByTable[t.id])">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></svg>
                  </button>
                </span>
              </template>
              <span v-else class="small muted">{{ t.status === 'blocked' ? 'Blocked' : t.seats + ' seats' }}</span>
              <span v-if="cart.pendingKeys.includes('table:' + t.id)" class="pending">items in cart</span>
            </div>
          </div>
        </section>
        <p v-if="!visibleTables.length" class="muted">No tables in this area</p>
      </template>

      <template v-else>
        <button class="btn btn-lg" @click="newNonTable(tab)">+ New {{ tab }} order</button>
        <div class="stack">
          <button v-for="a in takeaways" :key="a.order_id" class="card row-card" @click="pickOrder(a)">
            <span class="bold grow">{{ a.label }}</span>
            <span class="small muted">{{ a.items }} items · {{ mins(a.created_at) }} min</span>
            <span class="bold">{{ formatINR(a.amount) }}</span>
            <span v-if="a.ready_kots" class="flag">READY</span>
          </button>
          <p v-if="!takeaways.length" class="muted">No running {{ tab }} orders.</p>
        </div>
      </template>
    </div>

    <!-- ============ STEP 2: menu + order ============ -->
    <div v-else class="order">
      <section class="menu">
        <div class="row bar" :class="{ searching: searchFocus }">
          <button v-show="!searchFocus" class="btn btn-outline btn-sm" @click="back"><Icon name="back" /> Back</button>
          <input class="input" v-model="search" placeholder="Search item" @focus="searchFocus = true" @blur="searchFocus = false" />
          <button v-if="scanOn" v-show="!searchFocus" class="btn btn-outline btn-sm" @click="camera = true">Scan</button>
          <strong v-show="!searchFocus" class="where">{{ c.label }}</strong>
        </div>

        <p v-if="!menu" class="empty">Loading menu</p>
        <template v-else>
          <div class="chips" @pointerdown="chipDown" @pointermove="chipMove" @pointerup="chipUp" @pointerleave="chipUp" @wheel="chipWheel" @click.capture="chipClick">
            <button class="chip" :class="{ on: category === 'all' }" @click="category = 'all'">All</button>
            <button v-for="k in menu.categories" :key="k.id" class="chip" :class="{ on: category === k.id }" @click="category = k.id">{{ k.name }}</button>
          </div>
          <div class="igrid">
            <button v-for="i in items" :key="i.id" class="item card" :disabled="!i.available" @click="pickItem(i)">
              <span v-if="i.food_type !== 'none'" class="dot" :class="i.food_type" :title="i.food_type === 'non_veg' ? 'Non-veg' : i.food_type === 'egg' ? 'Contains egg' : 'Veg'"><i /></span>
              <span class="name">{{ i.name }}</span>
              <span class="price">{{ i.available ? (i.variants?.length ? 'from ' : '') + formatINR(fromPrice(i)) + (i.sold_by === 'weight' ? ' / kg' : '') : 'Sold out' }}</span>
              <span v-if="qtyOf(i.id)" class="qbadge">{{ qtyOf(i.id) }}</span>
            </button>
            <p v-if="!items.length" class="muted">No items found</p>
          </div>
        </template>
      </section>

      <button class="cartbar" @click="cartOpen = true">
        <span>{{ cart.count }} new</span>
        <span class="bold">{{ running ? formatINR(running.subtotal) + ' sent' : 'Nothing sent yet' }}</span>
        <span class="oc">Order <Icon name="up" /></span>
      </button>

      <aside class="cart card" :class="{ open: cartOpen }">
        <div class="row chead">
          <h2 class="grow">{{ c.label }}</h2>
          <button v-if="isTable && running" class="btn btn-ghost btn-sm" :disabled="!freeTables.length" @click="picker = 'move'">Move</button>
          <button v-if="isTable && running" class="btn btn-ghost btn-sm" :disabled="!otherRunning.length" @click="picker = 'merge'">Merge</button>
          <button class="btn btn-ghost btn-sm closecart" aria-label="Close" @click="cartOpen = false"><Icon name="x" /></button>
        </div>

        <div class="lines">
          <!-- already sent to the kitchen -->
          <template v-if="running">
            <div v-for="k in running.kots.filter((x) => x.status !== 'cancelled')" :key="k.id" class="kot" :class="'st-' + k.status">
              <div class="row">
                <strong class="grow">KOT #{{ k.no }}</strong>
                <span class="badge" :class="{ solid: k.status === 'ready' }">{{ statusText[k.status] || k.status }}</span>
                <button v-if="k.status === 'ready'" class="btn btn-sm" @click="serve(k)">Mark served</button>
                <button v-if="canCancelKot(k)" class="btn btn-outline btn-sm" @click="askCancel('kot', k)">Cancel KOT</button>
              </div>
              <div v-for="it in k.items" :key="it.id" class="small" :class="{ void: it.status === 'void' }">
                {{ lineQty(it) }} {{ it.name }}<span v-if="lineExtras(it)" class="muted"> · {{ lineExtras(it) }}</span><span v-if="it.note" class="muted"> ({{ it.note }})</span>
                <span v-if="it.status === 'void'"> (removed)</span>
              </div>
            </div>
          </template>

          <!-- new, not sent yet -->
          <div v-if="!cart.isEmpty" class="newhead bold small">NEW ITEMS (not sent yet)</div>
          <p v-if="cart.isEmpty && !running" class="muted empty">Tap an item to add it</p>
          <div v-for="(l, i) in c.lines" :key="i" class="line newline">
            <div class="info">
              <div class="ln">{{ l.name }}<span v-if="l.ratePerKg" class="muted"> · {{ weighLabel(l) }}</span></div>
              <div v-if="lineExtras(l)" class="small muted">{{ lineExtras(l) }}</div>
              <button class="link small muted" @click="noteOpen = noteOpen === i ? null : i">{{ l.note || '+ note' }}</button>
              <input v-if="noteOpen === i" class="input note" :value="l.note" maxlength="120" placeholder="e.g. less spicy" @input="cart.setNote(i, $event.target.value)" />
            </div>
            <div v-if="l.ratePerKg" class="qty"><button class="btn btn-secondary q" aria-label="Remove" @click="cart.remove(i)"><Icon name="x" /></button></div>
            <div v-else class="qty">
              <button class="btn btn-secondary q" aria-label="Less" @click="cart.dec(i)"><Icon name="minus" /></button>
              <span class="qn">{{ l.qty }}</span>
              <button class="btn btn-secondary q" aria-label="More" @click="cart.inc(i)"><Icon name="plus" /></button>
            </div>
            <div class="amt">{{ formatINR(l.price * l.qty) }}</div>
          </div>
        </div>

        <div class="totals">
          <div v-if="running" class="tr"><span>Sent so far</span><span>{{ formatINR(running.subtotal) }}</span></div>
          <div v-if="!cart.isEmpty" class="tr"><span>New items</span><span>{{ formatINR(cart.guide) }}</span></div>
          <p class="hint">Tax and discount are added on the bill</p>
        </div>

        <div class="actions">
          <button class="btn btn-outline" :disabled="cart.isEmpty" @click="cart.clear()">Clear</button>
          <button v-if="direct && canBill" class="btn" :disabled="cart.isEmpty || busy" @click="sendKot(true)">Bill &amp; pay</button>
          <button v-else-if="direct" class="btn" :disabled="cart.isEmpty || busy" @click="sendKot(false)">Save order</button>
          <button v-else class="btn" :disabled="cart.isEmpty || busy" @click="sendKot(false)">Send KOT</button>
        </div>
        <div v-if="running" class="actions two">
          <button v-if="mode === 'waiter'" class="btn btn-secondary" :disabled="running.bill_requested" @click="requestBill">
            {{ running.bill_requested ? 'Bill requested' : 'Request bill' }}
          </button>
          <button v-if="canBill && !(direct && !cart.isEmpty)" class="btn btn-secondary" :disabled="!cart.isEmpty" :title="cart.isEmpty ? '' : 'Send the new items first'" @click="payOrder = running.id; showPay = true">Bill &amp; pay</button>
        </div>
        <p v-if="canBill && running && !cart.isEmpty && !direct" class="hint">Send the new items to the kitchen before billing</p>
        <button v-if="running && canCancelAny" class="btn btn-outline" @click="askCancel('order', null, { id: running.id, label: c.label })">Cancel whole order</button>
      </aside>
    </div>

    <PayModal v-if="showPay && payOrder" :order-id="payOrder" @close="showPay = false; loadFloor()" @settled="loadFloor()" @paid="paid" />

    <Modal v-if="cancelAsk" :title="cancelAsk.kind === 'kot' ? `Cancel KOT #${cancelAsk.kot.no}?` : `Cancel the whole order of ${cancelAsk.order?.label}?`" @close="cancelAsk = null">
      <div class="stack">
        <p class="muted">
          {{ cancelAsk.kind === 'kot' ? 'Only this KOT is cancelled, the other KOTs stay.' : 'Every KOT of this order is cancelled and the table becomes free.' }}
          {{ cancelAsk.kind === 'kot' ? 'The kitchen is told and a cancel slip is printed.' : 'The kitchen is told.' }} This cannot be undone.
        </p>
        <div class="pick"><button v-for="r in reasons" :key="r" class="btn btn-outline btn-sm" :class="{ on: cancelAsk.reason === r }" @click="cancelAsk.reason = r">{{ r }}</button></div>
        <label class="field"><span class="label">Reason (required)</span>
          <input class="input" v-model="cancelAsk.reason" maxlength="200" placeholder="Why is it cancelled?" />
        </label>
      </div>
      <template #footer>
        <button class="btn btn-outline" @click="cancelAsk = null">Keep it</button>
        <button class="btn" :disabled="busy || cancelAsk.reason.trim().length < 3" @click="doCancel">{{ cancelAsk.kind === 'kot' ? 'Cancel & print' : 'Cancel order' }}</button>
      </template>
    </Modal>
    <CancelSlip80mm v-if="slip" :slip="slip" @close="slipClosed" />
    <BillPreview80mm v-if="receipt" :detail="receipt" @close="receipt = null; loadFloor()">
      <template #below>
        <div v-if="unpaidReceipt" class="cashbar">
          <p v-if="!shift.isOpen" class="small bold">Your cash shift is closed. Open it first (top bar), then collect.</p>
          <div class="row">
            <b class="grow">To collect {{ formatINR(receipt.bill.grand_total) }}</b>
            <input class="input cashin" type="number" min="0" step="0.01" inputmode="decimal" v-model="cashGiven" placeholder="Cash received" aria-label="Cash received" />
            <button class="btn" :disabled="cashBusy || !shift.isOpen" @click="collectCash">Collect cash</button>
          </div>
          <div v-if="cashChange != null" class="small bold">{{ cashChange >= 0 ? 'Return ' + formatINR(cashChange) : 'Short ' + formatINR(-cashChange) }}</div>
          <button v-if="canCancelAny" class="btn btn-outline" @click="cancelFromBill">Cancel order</button>
        </div>
      </template>
    </BillPreview80mm>

    <Modal v-if="quick" :title="quick.label" @close="quick = null">
      <div class="stack">
        <div v-for="k in quick.kots.filter((x) => x.status !== 'cancelled')" :key="k.id" class="kot">
          <div class="row"><strong class="grow">KOT #{{ k.no }}</strong><span class="badge" :class="{ solid: k.status === 'ready' }">{{ statusText[k.status] || k.status }}</span></div>
          <div v-for="it in k.items" :key="it.id" class="small" :class="{ void: it.status === 'void' }">{{ lineQty(it) }} {{ it.name }}<span v-if="lineExtras(it)" class="muted"> · {{ lineExtras(it) }}</span><span v-if="it.note" class="muted"> ({{ it.note }})</span></div>
        </div>
        <div class="tr bold"><span>Sent so far</span><span>{{ formatINR(quick.subtotal) }}</span></div>
      </div>
      <template #footer>
        <button v-if="canBill" class="btn btn-outline" @click="printBillOf({ order_id: quick.id, bill_id: quick.bill?.status === 'unpaid' ? quick.bill.id : null })">Print bill</button>
        <button class="btn" @click="openFromQuick">Open order</button>
      </template>
    </Modal>

    <Modal v-if="newOrder" title="New order" @close="newOrder = false">
      <div class="stack">
        <div class="pick">
          <button class="btn btn-outline" @click="startNew('takeaway')">Takeaway</button>
          <button class="btn btn-outline" @click="startNew('delivery')">Delivery</button>
        </div>
        <p class="small bold">Or a free table</p>
        <p v-if="!freeNow.length" class="muted">No free table right now</p>
        <div class="pick"><button v-for="t in freeNow" :key="t.id" class="btn btn-outline" @click="startNew('table', t)">{{ t.name }}</button></div>
      </div>
    </Modal>

    <CameraScan v-if="camera && c" @scan="onBarcode" @close="camera = false" />

    <ItemOptions v-if="optionsFor" :item="optionsFor" :groups="menu?.modifier_groups || []" @add="addWithOptions" @close="optionsFor = null" />

    <Modal v-if="weigh" :title="weigh.item.name" @close="weigh = null">
      <div class="stack">
        <p class="muted">{{ formatINR(weigh.item.price) }} per 1 Kg</p>
        <div class="seg two">
          <button :class="{ on: weigh.mode === 'weight' }" @click="weigh.mode = 'weight'">By weight</button>
          <button :class="{ on: weigh.mode === 'amount' }" @click="weigh.mode = 'amount'">By amount (₹)</button>
        </div>
        <template v-if="weigh.mode === 'weight'">
          <div class="pick">
            <button v-for="g in [100, 250, 500, 1000]" :key="g" class="btn btn-outline" :class="{ on: Number(weigh.grams) === g }" @click="weigh.grams = String(g)">{{ formatWeight(g) }}</button>
          </div>
          <label class="field"><span class="label">Or type the grams</span>
            <input class="input" type="number" min="10" max="50000" inputmode="numeric" v-model="weigh.grams" />
          </label>
        </template>
        <label v-else class="field"><span class="label">Customer wants this much (₹)</span>
          <input class="input" type="number" min="5" step="1" inputmode="decimal" v-model="weigh.amount" autofocus />
        </label>
        <div class="card pad weighsum">
          <template v-if="weighOk">
            <b>{{ weigh.mode === 'weight' ? formatWeight(weighGrams) + ' = ' + formatINR(weighAmount) : formatINR(weighAmount) + ' ≈ ' + formatWeight(weighGrams) }}</b>
          </template>
          <span v-else class="muted">{{ weigh.mode === 'weight' ? 'Enter 10 g to 50 kg' : 'Enter at least ₹5' }}</span>
        </div>
      </div>
      <template #footer>
        <button class="btn btn-outline" @click="weigh = null">Cancel</button>
        <button class="btn" :disabled="!weighOk" @click="confirmWeigh">Add to order</button>
      </template>
    </Modal>

    <Modal v-if="picker === 'move'" title="Move to which table?" @close="picker = null">
      <p v-if="!freeTables.length" class="muted">No free table available</p>
      <div class="pick"><button v-for="t in freeTables" :key="t.id" class="btn btn-outline" @click="doMove(t)">{{ t.name }}</button></div>
    </Modal>
    <Modal v-if="picker === 'merge'" title="Merge with which table?" @close="picker = null">
      <p class="hint">All items of the chosen table are added to this one, and that table becomes free</p>
      <div class="pick"><button v-for="a in otherRunning" :key="a.order_id" class="btn btn-outline" @click="doMerge(a)">{{ a.label }} · {{ formatINR(a.amount) }}</button></div>
    </Modal>
  </div>
</template>

<style scoped>
.oa { height: 100%; }
.wrap { padding: 16px; max-width: 1000px; margin: 0 auto; display: flex; flex-direction: column; gap: 16px; }
.head { display: flex; flex-direction: column; gap: 2px; }
.blocked { max-width: 460px; margin: 24px auto; }
.need { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 8px; }
.need li::before { content: ''; display: inline-block; width: 8px; height: 8px; margin-right: 8px; border: 1px solid currentColor; border-radius: 50%; }
.need li.done::before { background: currentColor; }
.oc { display: inline-flex; align-items: center; gap: 4px; }
.qty .q { display: inline-flex; align-items: center; justify-content: center; }
.need li.done { color: var(--c-text-muted); }

.seg { display: grid; grid-template-columns: repeat(3, 1fr); background: var(--c-secondary); border-radius: 10px; padding: 4px; gap: 4px; }
.seg button { border: 0; background: transparent; padding: 12px; border-radius: 8px; font-weight: 600; cursor: pointer; min-height: 40px; color: var(--c-on-secondary); }
.seg button.on { background: var(--c-active); color: var(--c-on-active); }
.chips { display: flex; gap: 8px; overflow-x: auto; padding-bottom: 8px; flex-shrink: 0; cursor: grab; user-select: none; }
@media (hover: none), (max-width: 600px) {
  .chips { scrollbar-width: none; padding-bottom: 2px; }
  .chips::-webkit-scrollbar { display: none; }
}
.chip { padding: 8px 16px; border-radius: 999px; white-space: nowrap; cursor: pointer; font-weight: 600; min-height: 40px; background: var(--c-surface); border: 1px solid var(--c-border-strong); }
.chip:hover { background: var(--c-hover); }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }

/* ---- step 1 ---- */
.top { display: flex; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
.top .head { flex: 1 1 220px; }
.bsearch { position: relative; flex: 0 1 260px; }
.hits { position: absolute; top: calc(100% + 4px); left: 0; right: 0; z-index: 30; display: flex; flex-direction: column; max-height: 300px; overflow: auto; min-width: 280px; }
.hit { display: flex; align-items: center; gap: 8px; padding: 12px 12px; border: 0; background: transparent; cursor: pointer; text-align: left; border-bottom: 1px solid var(--c-border); }
.hit:hover { background: var(--c-hover); }
.legend { display: flex; flex-wrap: wrap; gap: 8px 16px; font-size: 12px; color: var(--c-text-muted); }
.lg { display: inline-flex; align-items: center; gap: 8px; }
.lgdot { width: 12px; height: 12px; border-radius: 3px; border: 1px solid var(--c-border-strong); }
.sect { display: flex; flex-direction: column; gap: 8px; }
.sname { margin: 8px 0 0; font-size: 15px; font-weight: 600; }
.tgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(112px, 1fr)); gap: 28px 12px; padding-bottom: 12px; }
.tbtn { position: relative; display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 12px 12px 20px; cursor: pointer; text-align: left; min-height: 92px; border-radius: 10px; border: 1px solid var(--c-border-strong); color: var(--c-text); }
.tbtn:hover { border-color: var(--c-primary); }
.st-blank, .st-blocked { background: var(--c-table-blank); border-style: dashed; }
.st-blocked { opacity: .55; }
.st-running { background: var(--c-table-running); }
.st-kot { background: var(--c-table-kot); }
.st-attention { background: var(--c-table-attention); }
.st-printed { background: var(--c-table-printed); }
.lgdot.st-blank { background: var(--c-table-blank); border-style: dashed; }
.lgdot.st-running { background: var(--c-table-running); }
.lgdot.st-kot { background: var(--c-table-kot); }
.lgdot.st-attention { background: var(--c-table-attention); }
.lgdot.st-printed { background: var(--c-table-printed); }
.tbtn .muted { color: inherit; opacity: .7; }
.quick { position: absolute; left: 50%; bottom: -16px; transform: translateX(-50%); display: flex; gap: 8px; z-index: 2; }
.qbtn { display: grid; place-items: center; width: 32px; height: 28px; border-radius: 8px; cursor: pointer; border: 1px solid var(--c-border-strong); background: var(--c-surface); color: var(--c-text); padding: 0; box-shadow: 0 1px 4px var(--c-shadow); }
.qbtn:hover { background: var(--c-hover); }
.cashbar { padding: 12px 16px; border-bottom: 1px solid var(--c-border); display: flex; flex-direction: column; gap: 8px; background: var(--c-surface-alt); }
.cashin { max-width: 152px; }
.tname { font-size: 17px; font-weight: 600; }
.flag { margin-top: auto; padding: 2px 8px; border-radius: 6px; font-size: 11px; font-weight: 600; background: var(--c-active); color: var(--c-on-active); border: 1px solid var(--c-surface); }
.pending { position: absolute; top: 8px; right: 12px; font-size: 11px; font-weight: 600; }
.row-card { display: flex; align-items: center; gap: 12px; padding: 16px; cursor: pointer; text-align: left; width: 100%; }
.row-card:hover { border-color: var(--c-primary); }

/* ---- step 2 ---- */
.order { display: grid; grid-template-columns: 1fr 390px; gap: 16px; padding: 16px; height: 100%; }
.menu { display: flex; flex-direction: column; gap: 12px; min-height: 0; min-width: 0; }
.bar { gap: 12px; }
.bar .input { flex: 1; min-width: 0; }
.where { white-space: nowrap; }
.igrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 12px; overflow: auto; align-content: start; grid-auto-rows: max-content; padding-bottom: 80px; }
.item { position: relative; text-align: left; padding: 12px; cursor: pointer; display: flex; flex-direction: column; gap: 8px; min-height: 92px; height: auto; box-sizing: border-box; }
.item:hover:not(:disabled) { border-color: var(--c-primary); }
.item:active:not(:disabled) { background: var(--c-hover); }
.item:disabled { opacity: .5; cursor: not-allowed; }
.name { font-weight: 600; padding-right: 20px; overflow-wrap: anywhere; line-height: 1.35; }
.price { margin-top: auto; padding-top: 2px; color: var(--c-text-muted); font-weight: 600; flex-shrink: 0; }
.qbadge { position: absolute; bottom: 12px; right: 12px; min-width: 28px; height: 28px; padding: 0 8px; border-radius: 99px; display: grid; place-items: center; font-weight: 600; background: var(--c-active); color: var(--c-on-active); }
/* FSSAI food marks, same as the QR menu: green dot = veg, red triangle = non-veg, amber dot = egg (colors from palette.js) */
.dot { position: absolute; top: 12px; right: 12px; width: 16px; height: 16px; border: 1.5px solid var(--c-veg-mark); border-radius: 3px; display: grid; place-items: center; }
.dot i { width: 8px; height: 8px; border-radius: 50%; background: var(--c-veg-mark); }
.dot.non_veg { border-color: var(--c-non-veg-mark); }
.dot.non_veg i { background: var(--c-non-veg-mark); border-radius: 0; clip-path: polygon(50% 0, 100% 100%, 0 100%); }
.dot.egg { border-color: var(--c-egg-mark); }
.dot.egg i { background: var(--c-egg-mark); }

.cart { display: flex; flex-direction: column; gap: 12px; padding: 12px; min-height: 0; }
.closecart { display: none; }
.lines { flex: 1; overflow: auto; display: flex; flex-direction: column; min-height: 80px; gap: 8px; }
.lines .empty { margin: auto; }
.kot { border: 1px solid var(--c-border); border-radius: 10px; padding: 8px 12px; display: flex; flex-direction: column; gap: 4px; background: var(--c-surface-alt); }
/* KOT status colors come from the palette table tokens: sent/cooking = yellow, ready = orange, served = blue */
.kot { border-left: 4px solid var(--c-border-strong); }
.kot.st-new, .kot.st-preparing { background: var(--c-table-kot); }
.kot.st-ready { background: var(--c-table-attention); }
.kot.st-served { background: var(--c-table-running); }
.kot.st-pending_approval { background: var(--c-table-attention); }
.void { text-decoration: line-through; color: var(--c-text-faint); }
.newhead { margin-top: 4px; padding: 8px 12px; border-radius: 8px; background: var(--c-table-running); }
.line.newline { padding: 8px 12px; border: 1px dashed var(--c-border-strong); border-radius: 10px; background: var(--c-table-blank); }
.line { display: grid; grid-template-columns: 1fr auto 82px; gap: 8px; align-items: center; padding: 8px 0; border-bottom: 1px solid var(--c-border); }
.ln { font-weight: 600; }
.link { border: 0; background: transparent; cursor: pointer; padding: 0; text-align: left; }
.note { margin-top: 4px; min-height: 36px; padding: 4px 8px; }
.qty { display: flex; align-items: center; gap: 8px; }
.qty .q { min-height: 36px; min-width: 36px; padding: 0; font-size: 18px; }
.qn { min-width: 20px; text-align: center; font-weight: 600; }
.amt { text-align: right; font-weight: 600; }
.totals { display: flex; flex-direction: column; gap: 4px; border-top: 1px solid var(--c-border); padding-top: 8px; }
.tr { display: flex; justify-content: space-between; }
.actions { display: grid; grid-template-columns: 1fr 2fr; gap: 8px; }
.actions.two { grid-template-columns: 1fr; }
.cartbar { display: none; }
.pick { display: flex; flex-wrap: wrap; gap: 8px; }
.pick .btn.on { background: var(--c-active); color: var(--c-on-active); }
.seg.two { grid-template-columns: 1fr 1fr; }
.weighsum { text-align: center; font-size: 17px; }

/* ---- phone / small tablet: the order becomes a bottom sheet ---- */
@media (max-width: 900px) {
  .order { grid-template-columns: 1fr; padding: 12px; }
  .cartbar {
    display: flex; justify-content: space-between; align-items: center; gap: 8px; position: fixed; z-index: 40;
    left: 12px; right: 12px; bottom: calc(12px + env(safe-area-inset-bottom)); min-height: 52px; padding: 0 16px;
    border-radius: 14px; border: 0; cursor: pointer; font-weight: 600;
    background: var(--c-primary); color: var(--c-on-primary); box-shadow: 0 6px 24px var(--c-shadow);
  }
  .cart {
    position: fixed; z-index: 55; left: 0; right: 0; bottom: 0; max-height: 90dvh; border-radius: 18px 18px 0 0;
    transform: translateY(105%); transition: transform .22s; padding-bottom: calc(12px + env(safe-area-inset-bottom));
    box-shadow: 0 -8px 40px var(--c-shadow);
  }
  .cart.open { transform: none; }
  .closecart { display: inline-flex; }
}
@media (max-width: 600px) {
  .top { flex-wrap: wrap; gap: 8px; align-items: center; }
  .wrap { padding: 12px; gap: 8px; }
  .top { gap: 8px; }
  .top .head { flex: 1 1 100%; flex-direction: row; align-items: baseline; }
  .top .head h1 { font-size: 17px; margin: 0; }
  .top .head .muted { display: none; }
  .seg button { min-height: 36px; padding: 8px; font-size: 14px; }
  .chip { min-height: 32px; padding: 4px 16px; font-size: 14px; }
  .legend { gap: 4px 12px; font-size: 11px; }
  .bsearch { flex: 1 1 0; min-width: 0; }
  .top > .btn { flex: 0 0 auto; white-space: nowrap; min-height: 36px; padding: 4px 12px; font-size: 13px; }
  .bsearch .input { min-height: 36px; padding: 4px 12px; font-size: 13px; }
}
@media (max-width: 480px) {
  .tgrid { grid-template-columns: repeat(2, 1fr); }
  .igrid { grid-template-columns: repeat(2, 1fr); }
  .bar { flex-wrap: nowrap; gap: 8px; }
  .bar > * { flex-shrink: 0; white-space: nowrap; }
  .bar .input { flex: 1 1 0; min-width: 0; flex-shrink: 1; min-height: 36px; padding: 4px 12px; font-size: 13px; }
  .where { max-width: 38vw; overflow: hidden; text-overflow: ellipsis; }
}
</style>
