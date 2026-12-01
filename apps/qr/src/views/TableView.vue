<script setup>
/**
 * The guest's phone: scan the table QR -> see the menu -> staff approve -> order -> watch status -> bill -> pay by UPI.
 * Security lives on the server: the table always comes from this phone's own session, never from this page.
 */
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useRoute } from 'vue-router'
import QRCode from 'qrcode'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import Modal from '@shared/ui/Modal.vue'
import ItemOptions from '@shared/ui/ItemOptions.vue'

const route = useRoute()
const toast = useToast()
const token = route.params.token

const info = ref(null)
const invalid = ref('')
const sess = ref(null)
const cat = ref('all')
const lines = ref([])
const cartOpen = ref(false)
const busy = ref(false)
const showJoin = ref(null)       // 'new' | 'pin'
const guest = ref('')
const pin = ref('')
const upiSvg = ref('')
const wasActive = ref(false)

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

const ordering = computed(() => sess.value?.state === 'active' && sess.value?.device === 'active')
const waiting = computed(() => sess.value && ['pending'].includes(sess.value.state) || sess.value?.device === 'pending')
const ended = computed(() => wasActive.value && sess.value?.state === 'none')
const bill = computed(() => sess.value?.bill)

const items = computed(() => (info.value?.items || []).filter((i) => cat.value === 'all' || i.category_id === cat.value))
// when any dish has a photo, dishes without one get an empty frame so the rows stay lined up
const hasPhotos = computed(() => (info.value?.items || []).some((i) => i.image))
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
import { watch } from 'vue'
watch(upiLink, async (l) => { upiSvg.value = l ? await QRCode.toString(l, { type: 'svg', margin: 0 }) : '' }, { immediate: true })

const kotText = { pending_approval: 'Waiting for staff', new: 'Sent to kitchen', preparing: 'Being cooked', ready: 'Ready, on its way', served: 'Served' }
</script>

<template>
  <div class="page-wrap">
    <div v-if="invalid" class="center"><div class="card box"><h2>Oops</h2><p class="muted">{{ invalid }}</p></div></div>
    <p v-else-if="!info" class="empty">Loading menu...</p>

    <template v-else>
      <header class="hero">
        <div>
          <h1>{{ info.outlet }}</h1>
          <div class="muted">Table {{ info.table }}</div>
        </div>
      </header>

      <!-- finished -->
      <div v-if="ended" class="card pad stack done">
        <h2>Thank you!</h2>
        <p class="muted">Your payment is complete and this table's session has ended. We hope to see you again.</p>
      </div>

      <template v-else>
        <!-- how it works: many guests have never ordered from a phone before -->
        <details v-if="info.ordering_enabled" class="card pad guide" :open="!ordering">
          <summary class="bold">How to order from your phone</summary>
          <ol class="steps">
            <li><b>Tap "Start ordering".</b> A waiter confirms your table, it takes a moment.</li>
            <li><b>Pick your dishes.</b> Tap a photo to see it bigger. Tap <b>Add</b>, and choose a size or extras if it asks.</li>
            <li><b>Tap "Review", then "Place order".</b> The staff confirm it and the kitchen starts cooking.</li>
            <li><b>Want more later?</b> Just add again. When you finish, ask for the bill here and pay at the counter or by UPI.</li>
          </ol>
          <p class="small muted">Stuck? Call your waiter any time.</p>
        </details>

        <!-- waiting for staff -->
        <div v-if="waiting" class="card pad stack">
          <h3>Waiting for the staff to approve your table…</h3>
          <p class="muted small">A waiter will confirm you in a moment. You can browse the menu meanwhile.</p>
        </div>

        <!-- live order status -->
        <section v-if="ordering" class="stack">
          <div v-if="sess.table_pin" class="card pad pinbox">
            <div class="small muted">Friends at your table can join with this PIN</div>
            <div class="pin">{{ sess.table_pin }}</div>
          </div>

          <div v-if="sess.orders?.length" class="card pad stack">
            <h3>Your orders</h3>
            <div v-for="k in sess.orders" :key="k.no" class="kot">
              <div class="row"><b class="grow">Order #{{ k.no }}</b><span class="badge" :class="{ solid: k.status === 'ready' }">{{ kotText[k.status] || k.status }}</span></div>
              <div v-for="(it, n) in k.items" :key="n" class="small" :class="{ void: it.status === 'void' }">{{ it.weight_g ? formatWeight(it.weight_g) : it.qty + ' ×' }} {{ it.name }}<span v-if="lineExtras(it)" class="muted"> · {{ lineExtras(it) }}</span></div>
            </div>
            <div v-if="sess.estimate && !bill" class="est">
              <div class="row"><span class="grow muted">Items</span><span>{{ formatINR(sess.estimate.subtotal) }}</span></div>
              <div v-if="sess.estimate.cgst" class="row small muted"><span class="grow">GST</span><span>{{ formatINR(sess.estimate.cgst + sess.estimate.sgst) }}</span></div>
              <div class="row bold"><span class="grow">Total so far (approx.)</span><span>{{ formatINR(sess.estimate.total) }}</span></div>
            </div>
          </div>

          <!-- the bill -->
          <div v-if="bill" class="card pad stack">
            <h3>Your bill</h3>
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
          </div>
          <button v-else-if="sess.orders?.length" class="btn btn-outline btn-lg" :disabled="busy || sess.bill_requested" @click="askBill">
            {{ sess.bill_requested ? 'Bill requested. Please wait' : 'Request the bill' }}
          </button>
        </section>

        <!-- menu -->
        <section class="stack">
          <h2>{{ ordering ? 'Add more' : 'Menu' }}</h2>
          <p v-if="!info.ordering_enabled" class="muted">Ordering from your phone is not available here. Please ask your waiter.</p>
          <div class="chips">
            <button class="chip" :class="{ on: cat === 'all' }" @click="cat = 'all'">All</button>
            <button v-for="c in info.categories" :key="c.id" class="chip" :class="{ on: cat === c.id }" @click="cat = c.id">{{ c.name }}</button>
          </div>
          <p v-if="info.taxes_extra" class="hint">Prices are before GST. Tax is added on the bill.</p>
          <div class="list card">
            <div v-for="i in items" :key="i.id" class="list-row mi">
              <button v-if="i.image" class="pic" :aria-label="'See ' + i.name" @click="zoom = i"><img :src="i.image" :alt="i.name" loading="lazy" /></button>
              <span v-else-if="hasPhotos" class="pic none" aria-hidden="true" />
              <span class="dot" :class="i.food_type" />
              <div class="grow"><div class="title">{{ i.name }}</div><div v-if="i.description" class="small muted">{{ i.description }}</div></div>
              <div class="bold">{{ i.variants?.length ? 'from ' : '' }}{{ formatINR(fromPrice(i)) }}{{ i.sold_by === 'weight' ? ' / kg' : '' }}</div>
              <div v-if="ordering && i.sold_by === 'weight'" class="small muted">Ask staff</div>
              <div v-else-if="ordering" class="qty">
                <template v-if="qty(i.id) && !hasOpts(i)">
                  <button class="btn btn-secondary q" @click="dec(i)">−</button><b>{{ qty(i.id) }}</b><button class="btn btn-secondary q" @click="add(i)">+</button>
                </template>
                <template v-else>
                  <b v-if="qty(i.id)">{{ qty(i.id) }}</b>
                  <button class="btn btn-outline btn-sm" @click="tapAdd(i)">Add</button>
                </template>
              </div>
            </div>
            <p v-if="!items.length" class="empty">Nothing here.</p>
          </div>
        </section>

        <!-- start ordering -->
        <div v-if="info.ordering_enabled && !ordering && !waiting" class="start card pad stack">
          <button class="btn btn-lg btn-block" @click="showJoin = 'new'">Start ordering</button>
          <button class="btn btn-ghost btn-sm" @click="showJoin = 'pin'">My friends already started. I have the table PIN</button>
        </div>

        <button v-if="ordering && count" class="cartbar" @click="cartOpen = true">
          <span>{{ count }} item{{ count === 1 ? '' : 's' }}</span><span class="bold">{{ formatINR(total) }}</span><span>Review ▲</span>
        </button>
      </template>
    </template>

    <Modal v-if="showJoin" :title="showJoin === 'new' ? 'Start ordering' : 'Join with table PIN'" @close="showJoin = null">
      <form id="joinform" class="stack" @submit.prevent="join">
        <label v-if="showJoin === 'new'" class="field"><span class="label">Your name (optional)</span><input class="input" v-model="guest" maxlength="40" placeholder="So the waiter knows who you are" /></label>
        <label v-else class="field"><span class="label">Table PIN</span><input class="input pininput" v-model="pin" inputmode="numeric" maxlength="4" required autofocus placeholder="••••" /></label>
        <p v-if="showJoin === 'new'" class="hint">A waiter will confirm your table before you can order.</p>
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
        <div v-for="l in lines" :key="l.key" class="row"><span class="grow">{{ l.name }}<span v-if="lineExtras(l)" class="muted small"><br />{{ lineExtras(l) }}</span></span>
          <button class="btn btn-secondary q" @click="dec(l)">−</button><b>{{ l.qty }}</b><button class="btn btn-secondary q" @click="inc(l)">+</button>
          <span class="amt">{{ formatINR(l.qty * l.price) }}</span></div>
        <div class="row bold"><span class="grow">Total (before tax)</span><span>{{ formatINR(total) }}</span></div>
        <p class="hint">The staff confirm your order, then it goes to the kitchen.</p>
      </div>
      <template #footer><button class="btn btn-outline" @click="cartOpen = false">Back</button><button class="btn" :disabled="busy" @click="order">Place order</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.page-wrap { max-width: 560px; margin: 0 auto; padding: 14px 14px 110px; display: flex; flex-direction: column; gap: 14px; }
.center { text-align: center; }
.box { padding: 24px; display: flex; flex-direction: column; gap: 8px; text-align: center; margin: 40px auto; }
.hero { padding: 6px 2px; }
.done { text-align: center; }
.chips { display: flex; gap: 8px; overflow-x: auto; padding-bottom: 2px; }
.chip { padding: 7px 16px; border-radius: 999px; white-space: nowrap; cursor: pointer; font-weight: 600; min-height: 38px; background: var(--c-surface); border: 1px solid var(--c-border-strong); }
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.mi .title { white-space: normal; }
.mi { align-items: flex-start; }
.pic { width: 76px; height: 76px; padding: 0; border: 1px solid var(--c-border); border-radius: 12px; overflow: hidden; flex-shrink: 0; cursor: pointer; background: var(--c-secondary); }
.pic.none { border-style: dashed; cursor: default; }
.pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
.bigpic { width: 100%; max-height: 60dvh; object-fit: cover; border-radius: 12px; }
.guide summary { cursor: pointer; }
.steps { margin: 10px 0 6px; padding-left: 20px; display: flex; flex-direction: column; gap: 8px; }
.dot { width: 14px; height: 14px; border: 2px solid var(--c-text); flex-shrink: 0; }
.dot.veg { border-radius: 2px; } .dot.non_veg { border-radius: 50%; background: var(--c-text); }
.dot.egg { border-radius: 2px; background: var(--c-text-muted); } .dot.none { display: none; }
.qty { display: flex; align-items: center; gap: 8px; }
.q { min-height: 36px; min-width: 36px; padding: 0; font-size: 18px; }
.amt { min-width: 70px; text-align: right; }
.kot { border-top: 1px solid var(--c-border); padding-top: 8px; display: flex; flex-direction: column; gap: 3px; }
.void { text-decoration: line-through; color: var(--c-text-faint); }
.est { border-top: 1px dashed var(--c-border-strong); padding-top: 8px; display: flex; flex-direction: column; gap: 3px; }
.pinbox { text-align: center; }
.pin { font-size: 30px; font-weight: 800; letter-spacing: 8px; }
.pininput { font-size: 24px; text-align: center; letter-spacing: 8px; }
.grand { font-size: 20px; font-weight: 800; }
.qr { width: 170px; height: 170px; padding: 8px; background: var(--c-paper); color: var(--c-paper-ink); border-radius: 8px; box-sizing: content-box; }
.qr :deep(svg) { width: 100%; height: 100%; display: block; }
.start { position: sticky; bottom: calc(12px + env(safe-area-inset-bottom)); box-shadow: 0 6px 24px var(--c-shadow); }
.cartbar {
  position: fixed; left: 14px; right: 14px; bottom: calc(12px + env(safe-area-inset-bottom)); max-width: 532px; margin: 0 auto; z-index: 40;
  display: flex; justify-content: space-between; align-items: center; min-height: 54px; padding: 0 16px; border-radius: 14px; border: 0;
  cursor: pointer; font-weight: 600; background: var(--c-primary); color: var(--c-on-primary); box-shadow: 0 6px 24px var(--c-shadow);
}
</style>
