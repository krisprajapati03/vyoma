<script setup>
// Manager's order history: look up any order, remove a wrong item, cancel an order, reprint a bill,
// delete one bill or many at once, and renumber (backfill) the restaurant's internal bill sequence.
// Filters live in the table's own header (click a column label), the way an order table in any
// e-commerce back office works. No date filter at all: every order shows, newest first, paged.
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise } from '@shared/api/money'
import { lineQty } from '@shared/api/weight'
import Modal from '@shared/ui/Modal.vue'
import BillPreview80mm from '@shared/ui/BillPreview80mm.vue'

const auth = useAuth()
const toast = useToast()

const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(50)
const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))
const loading = ref(true)
const open = ref(null)       // order detail
const mode = ref('view')     // 'view' (read-only) or 'edit' (remove item / cancel), for the open modal
const reason = ref(null)     // { kind: 'item'|'cancel'|'delete_bill'|'delete_bulk', itemId?, billId?, ids?, text }
const bulkResult = ref(null) // last bulk-delete response, shown when something in it failed
const receipt = ref(null)
const busy = ref(false)

// ----- filters: each lives behind its own column header (openFilter names which one is open)
const openFilter = ref(null)
const toggleFilter = (name) => { openFilter.value = openFilter.value === name ? null : name }
const onKey = (e) => { if (e.key === 'Escape') openFilter.value = null }
onMounted(() => document.addEventListener('keydown', onKey))
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))

const q = ref('')        // order column: invoice / table / order#
const status = ref('')   // '' | open | billed | paid | cancelled
const orderType = ref('') // '' | dine_in | takeaway | delivery | qr
const staff = ref('')     // '' | a created_by name
const minAmt = ref('')
const maxAmt = ref('')

const statusNames = { open: 'Running', billed: 'Billed', paid: 'Paid', cancelled: 'Cancelled' }
const statusOptions = [['', 'All'], ...Object.entries(statusNames)]
const typeLabel = { dine_in: 'Dine-in', takeaway: 'Takeaway', delivery: 'Delivery', qr: 'QR' }
const typeOptions = [['', 'All'], ...Object.entries(typeLabel)]
const typeOf = (r) => (r.source === 'qr' ? 'qr' : r.order_type)
const staffOptions = computed(() => [...new Set(rows.value.map((r) => r.created_by).filter(Boolean))].sort())

// what each header button shows: the column name normally, or the active filter's value
const headerLabel = computed(() => ({
  order: q.value ? `"${q.value}"` : 'Order',
  status: status.value ? statusNames[status.value] : 'Status',
  type: orderType.value ? typeLabel[orderType.value] : 'Type',
  staff: staff.value || 'Staff',
  amount: (minAmt.value !== '' || maxAmt.value !== '') ? `₹${minAmt.value || 0}\u2013${maxAmt.value || '\u221e'}` : 'Amount',
}))
const headerActive = computed(() => ({
  order: !!q.value, status: !!status.value,
  type: !!orderType.value, staff: !!staff.value, amount: minAmt.value !== '' || maxAmt.value !== '',
}))

function applySearch() { openFilter.value = null; page.value = 1; load() }
function pickStatus(v) { status.value = v; openFilter.value = null; page.value = 1; load() }
function pickType(v) { orderType.value = v; openFilter.value = null; page.value = 1; load() }
function pickStaff(v) { staff.value = v; openFilter.value = null; page.value = 1; load() }
function applyAmount() { openFilter.value = null; page.value = 1; load() }
function clearAmount() { minAmt.value = ''; maxAmt.value = ''; page.value = 1; load() }
function goToPage(p) { if (p < 1 || p > totalPages.value) return; page.value = p; load() }

// ----- bulk selection (eligible bills only, current page only), for "Delete selected"
const selected = ref(new Set())
const canDeleteRow = (r) => r.bill_id && !r.bill_deleted && (r.status === 'billed' || r.status === 'paid') && auth.can('bill.delete')
const eligibleIds = computed(() => rows.value.filter(canDeleteRow).map((r) => r.bill_id))
const allSelected = computed(() => eligibleIds.value.length > 0 && eligibleIds.value.every((id) => selected.value.has(id)))
function toggleSelectAll() {
  selected.value = allSelected.value ? new Set() : new Set(eligibleIds.value)
}
function toggleSelect(id) {
  const s = new Set(selected.value)
  s.has(id) ? s.delete(id) : s.add(id)
  selected.value = s
}

// ----- bill numbering (backfill): preview the renumbering, then run it
const resequence = ref(null) // { loading, plan: [...] } while the panel is open
async function openResequence() {
  resequence.value = { loading: true, plan: [] }
  try { resequence.value = { loading: false, plan: await api('/bills/resequence/preview') } }
  catch (e) { toast.error(e.message); resequence.value = null }
}
async function runResequence() {
  busy.value = true
  try {
    const res = await api('/bills/resequence/run', { method: 'POST' })
    resequence.value = { loading: false, plan: res.bills }
    toast.ok(res.renumbered ? `${res.renumbered} of ${res.bills_count} bill(s) renumbered` : 'Already in order, nothing to renumber')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function load() {
  loading.value = true
  selected.value = new Set()
  try {
    const p = new URLSearchParams({
      status: status.value, q: q.value, type: orderType.value, staff: staff.value, page: page.value,
      min_amount: minAmt.value === '' ? '' : toPaise(minAmt.value),
      max_amount: maxAmt.value === '' ? '' : toPaise(maxAmt.value),
    })
    const res = await api('/orders?' + p)
    rows.value = res.rows
    total.value = res.total
    pageSize.value = res.page_size
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

async function show(r, m) {
  mode.value = m
  try { open.value = await api(`/orders/${r.id}`) } catch (e) { toast.error(e.message) }
}
const running = (o) => o && ['open', 'billed'].includes(o.status)

async function submitReason() {
  const r = reason.value
  busy.value = true
  try {
    if (r.kind === 'item') open.value = await api(`/orders/${open.value.id}/items/${r.itemId}/void`, { method: 'POST', body: { reason: r.text } })
    else if (r.kind === 'delete_bill') { await api(`/bills/${r.billId}`, { method: 'DELETE', body: { reason: r.text } }); open.value = null }
    else if (r.kind === 'delete_bulk') {
      const res = await api('/bills/delete-bulk', { method: 'POST', body: { ids: r.ids, reason: r.text } })
      selected.value = new Set()
      if (res.deleted === res.count) toast.ok(`${res.deleted} bill(s) deleted`)
      else {
        toast.error(`${res.deleted} of ${res.count} bill(s) deleted — see details`)
        // label each result against the list as it stands NOW: a successfully deleted order's row
        // is gone once load() below refreshes the list, and resultLabel could only show its bare id
        bulkResult.value = res.results.map((x) => ({ ...x, label: resultLabel(x.id) }))
      }
    }
    else { await api(`/orders/${open.value.id}/cancel`, { method: 'POST', body: { reason: r.text } }); open.value = null }
    reason.value = null
    if (r.kind === 'item') toast.ok('Item removed')
    else if (r.kind === 'delete_bill') toast.ok('Bill deleted')
    else if (r.kind === 'cancel') toast.ok('Order cancelled')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function reprint(o) {
  try { receipt.value = await api(`/bills/${o.bill.id}?reprint=1`) } catch (e) { toast.error(e.message) }
}
function resultLabel(id) {
  const r = rows.value.find((x) => x.bill_id === id)
  return r ? (r.invoice_no || r.label) : id
}

const badge = { open: '', billed: 'solid', paid: '', cancelled: 'off' }
const time = (iso) => new Date(iso).toLocaleString('en-IN', { dateStyle: 'short', timeStyle: 'short' })
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Orders</h1><button v-if="auth.can('bill.resequence')" class="btn btn-outline btn-sm" @click="openResequence">Bill numbering</button></div>

    <div v-if="selected.size" class="bulkbar">
      <span class="grow small">{{ selected.size }} selected</span>
      <button type="button" class="btn btn-outline btn-sm" @click="selected = new Set()">Clear</button>
      <button type="button" class="btn btn-sm" @click="reason = { kind: 'delete_bulk', ids: [...selected], text: '' }">Delete selected</button>
    </div>

    <div v-if="openFilter" class="filter-scrim" @click="openFilter = null"></div>

    <p v-if="loading" class="empty card">Loading...</p>
    <p v-else-if="!rows.length" class="empty card">No orders for this selection.</p>
    <div v-else class="table">
        <div class="thead">
          <div class="th check"><input type="checkbox" :disabled="!eligibleIds.length" :checked="allSelected" title="Select all eligible bills on this page" @change="toggleSelectAll" /></div>

          <div class="th" :class="{ active: headerActive.order }">
            <button type="button" class="thbtn" @click="toggleFilter('order')">{{ headerLabel.order }} <span class="caret">⌄</span></button>
            <div v-if="openFilter === 'order'" class="filter-panel searchpanel">
              <input class="input" v-model="q" placeholder="Invoice, table or order #" autofocus @keyup.enter="applySearch" />
              <div class="row"><button v-if="q" type="button" class="btn btn-outline btn-sm" @click="q = ''; applySearch()">Clear</button><button type="button" class="btn btn-sm" @click="applySearch">Search</button></div>
            </div>
          </div>

          <div class="th">Time</div>

          <div class="th" :class="{ active: headerActive.type }">
            <button type="button" class="thbtn" @click="toggleFilter('type')">{{ headerLabel.type }} <span class="caret">⌄</span></button>
            <div v-if="openFilter === 'type'" class="filter-panel">
              <button v-for="[v, lbl] in typeOptions" :key="v" type="button" class="opt" :class="{ active: orderType === v }" @click="pickType(v)">{{ lbl }}</button>
            </div>
          </div>

          <div class="th" :class="{ active: headerActive.staff }">
            <button type="button" class="thbtn" @click="toggleFilter('staff')">{{ headerLabel.staff }} <span class="caret">⌄</span></button>
            <div v-if="openFilter === 'staff'" class="filter-panel">
              <button type="button" class="opt" :class="{ active: staff === '' }" @click="pickStaff('')">All</button>
              <button v-for="s in staffOptions" :key="s" type="button" class="opt" :class="{ active: staff === s }" @click="pickStaff(s)">{{ s }}</button>
            </div>
          </div>

          <div class="th" :class="{ active: headerActive.amount }">
            <button type="button" class="thbtn" @click="toggleFilter('amount')">{{ headerLabel.amount }} <span class="caret">⌄</span></button>
            <div v-if="openFilter === 'amount'" class="filter-panel amountpanel rightend">
              <label class="small muted">Min (₹)<input class="input" type="number" min="0" v-model="minAmt" /></label>
              <label class="small muted">Max (₹)<input class="input" type="number" min="0" v-model="maxAmt" /></label>
              <div class="row"><button type="button" class="btn btn-outline btn-sm" @click="clearAmount">Clear</button><button type="button" class="btn btn-sm" @click="applyAmount">Apply</button></div>
            </div>
          </div>

          <div class="th" :class="{ active: headerActive.status }">
            <button type="button" class="thbtn" @click="toggleFilter('status')">{{ headerLabel.status }} <span class="caret">⌄</span></button>
            <div v-if="openFilter === 'status'" class="filter-panel rightend">
              <button v-for="[v, lbl] in statusOptions" :key="v" type="button" class="opt" :class="{ active: status === v }" @click="pickStatus(v)">{{ lbl }}</button>
            </div>
          </div>

          <div class="th actionshead">Actions</div>
        </div>

        <div v-for="r in rows" :key="r.id" class="tr">
          <div class="td check"><input v-if="canDeleteRow(r)" type="checkbox" :checked="selected.has(r.bill_id)" @change="toggleSelect(r.bill_id)" /></div>
          <div class="td order">
            <div class="title">{{ r.label }}</div>
            <div class="small muted">{{ r.items }} items<span v-if="r.invoice_no"> · {{ r.invoice_no }}</span><span v-if="r.bill_seq_no"> · #{{ r.bill_seq_no }}</span></div>
          </div>
          <div class="td small muted">{{ time(r.created_at) }}</div>
          <div class="td small">{{ typeLabel[typeOf(r)] || 'Dine-in' }}</div>
          <div class="td small muted">{{ r.created_by || r.source }}</div>
          <div class="td amount bold">{{ formatINR(r.total) }}</div>
          <div class="td">
            <span v-if="r.bill_deleted" class="badge off sm">deleted</span>
            <span v-else class="badge" :class="badge[r.status]">{{ r.status === 'open' ? 'running' : r.status }}</span>
          </div>
          <div class="td actions">
            <button type="button" class="btn btn-ghost btn-sm" @click="show(r, 'view')">View</button>
            <button v-if="running(r) && auth.can('order.void')" type="button" class="btn btn-ghost btn-sm" @click="show(r, 'edit')">Edit</button>
            <button v-if="canDeleteRow(r)" type="button" class="btn btn-outline btn-sm" @click="reason = { kind: 'delete_bill', billId: r.bill_id, text: '' }">Delete</button>
          </div>
        </div>
      </div>

    <div v-if="!loading && rows.length" class="pager">
      <span class="small muted">Showing {{ (page - 1) * pageSize + 1 }}–{{ Math.min(page * pageSize, total) }} of {{ total }}</span>
      <span class="spacer"></span>
      <button type="button" class="btn btn-outline btn-sm" :disabled="page <= 1" @click="goToPage(page - 1)">Prev</button>
      <span class="small muted">Page {{ page }} of {{ totalPages }}</span>
      <button type="button" class="btn btn-outline btn-sm" :disabled="page >= totalPages" @click="goToPage(page + 1)">Next</button>
    </div>

    <Modal v-if="open" :title="open.label" wide @close="open = null">
      <div class="stack">
        <div class="row wrap">
          <span class="badge" :class="badge[open.status]">{{ open.status === 'open' ? 'running' : open.status }}</span>
          <span class="muted small">{{ time(open.created_at) }}</span>
          <span v-if="open.bill" class="badge">{{ open.bill.invoice_no }}</span>
          <span v-if="open.bill?.bill_seq_no" class="badge">bill #{{ open.bill.bill_seq_no }}</span>
          <span v-if="open.bill?.deleted" class="badge off">bill deleted</span>
          <span v-if="mode === 'view'" class="badge off">read-only</span>
        </div>

        <div v-for="k in open.kots" :key="k.id" class="kot">
          <div class="row"><strong class="grow">KOT #{{ k.no }}</strong><span class="badge off">{{ k.status.replace('_', ' ') }}</span></div>
          <div v-for="it in k.items" :key="it.id" class="row it" :class="{ void: it.status === 'void' }">
            <span class="grow">{{ lineQty(it) }} {{ it.name }}<span v-if="it.note" class="muted"> ({{ it.note }})</span>
              <span v-if="it.status === 'void'" class="small"> — removed: {{ it.void_reason }}</span></span>
            <span>{{ formatINR(it.unit_price * it.qty) }}</span>
            <button v-if="mode === 'edit' && running(open) && it.status === 'active' && auth.can('order.void')" class="btn btn-ghost btn-sm" @click="reason = { kind: 'item', itemId: it.id, text: '' }">Remove</button>
          </div>
        </div>

        <div class="row bold"><span class="grow">Items total (before tax)</span><span>{{ formatINR(open.subtotal) }}</span></div>
        <div v-if="open.bill" class="row bold"><span class="grow">Bill total</span><span>{{ formatINR(open.bill.grand_total) }} ({{ open.bill.status }})</span></div>
      </div>
      <template #footer>
        <button v-if="open.bill && auth.can('bill.reprint')" class="btn btn-outline" @click="reprint(open)">Reprint bill</button>
        <button v-if="mode === 'edit' && running(open) && auth.can('order.void')" class="btn btn-outline" @click="reason = { kind: 'cancel', text: '' }">Cancel order</button>
        <button class="btn" @click="open = null">Close</button>
      </template>
    </Modal>

    <Modal v-if="reason" :title="{ item: 'Remove this item', delete_bill: 'Delete this bill', delete_bulk: `Delete ${reason.ids?.length} bills`, cancel: 'Cancel this order' }[reason.kind]" @close="reason = null">
      <form id="reasonform" class="stack" @submit.prevent="submitReason">
        <p v-if="reason.kind === 'delete_bill'" class="hint">This permanently removes the bill — its invoice, amounts and payments — from the database. This cannot be undone. Run backfill afterwards to reclaim its number.</p>
        <p v-if="reason.kind === 'delete_bulk'" class="hint">Same reason is recorded against each of the {{ reason.ids.length }} bills. This permanently removes them — invoices, amounts and payments — from the database. This cannot be undone. Run backfill afterwards to reclaim the numbers.</p>
        <label class="field"><span class="label">Reason (required)</span>
          <input class="input" v-model="reason.text" maxlength="200" minlength="3" required autofocus placeholder="e.g. customer changed mind" />
        </label>
        <p class="hint">This is saved with your name in the audit log.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="reason = null">Back</button><button class="btn" form="reasonform" :disabled="busy">Confirm</button></template>
    </Modal>

    <!-- bulk delete: what happened to each bill, shown only when at least one could not be deleted -->
    <Modal v-if="bulkResult" title="Bulk delete results" @close="bulkResult = null">
      <div class="list">
        <div v-for="res in bulkResult" :key="res.id" class="list-row">
          <div class="grow">{{ res.label }}</div>
          <span class="badge" :class="res.deleted ? '' : 'off'">{{ res.deleted ? 'deleted' : res.error }}</span>
        </div>
      </div>
      <template #footer><button class="btn" @click="bulkResult = null">Close</button></template>
    </Modal>

    <!-- bill numbering: preview the backfill, then run it -->
    <Modal v-if="resequence" title="Bill numbering (backfill)" wide @close="resequence = null">
      <div class="stack">
        <p class="muted small">This renumbers the restaurant's internal bill sequence so deleted bills leave no gap. The legal tax invoice number never changes.</p>
        <p v-if="resequence.loading" class="empty">Loading...</p>
        <p v-else-if="!resequence.plan.length" class="empty">No live bills to number yet.</p>
        <div v-else class="list">
          <div v-for="p in resequence.plan" :key="p.bill_id" class="list-row" :class="{ changed: p.changed }">
            <div class="grow">
              <div class="title">{{ p.invoice_no }}</div>
              <div class="small muted">{{ time(p.created_at) }} · {{ formatINR(p.grand_total) }}</div>
            </div>
            <div class="bold">{{ p.old_seq_no ?? '—' }} &rarr; {{ p.new_seq_no }}</div>
          </div>
        </div>
      </div>
      <template #footer>
        <button class="btn btn-outline" @click="resequence = null">Close</button>
        <button v-if="auth.can('bill.resequence') && resequence.plan?.some((p) => p.changed)" class="btn" :disabled="busy" @click="runResequence">Run backfill</button>
      </template>
    </Modal>

    <BillPreview80mm v-if="receipt" :detail="receipt" @close="receipt = null" />
  </div>
</template>

<style scoped>
/* ---------- table: 60% surface, 30% border/muted structure, 10% primary (active filters, selection, CTAs) ---------- */
.bulkbar { display: flex; align-items: center; gap: 10px; padding: 8px 12px; border: 1px solid var(--c-border); border-radius: 10px; background: var(--c-surface-alt); }
/* no overflow:hidden here: a column's filter popover can be taller than the table itself, and
   clipping it is worse than a square corner - rounding comes from each edge row instead */
.table { min-width: 940px; border: 1px solid var(--c-border); border-radius: 12px; background: var(--c-surface); }
.thead, .tr { display: grid; grid-template-columns: 32px minmax(200px, 2fr) 112px 96px 112px 104px 92px 172px; gap: 8px; align-items: center; }
.thead { background: var(--c-surface-alt); border-bottom: 1px solid var(--c-border); padding: 0 12px; border-radius: 12px 12px 0 0; }
.tr:last-child { border-radius: 0 0 12px 12px; }
.th { position: relative; padding: 10px 2px; font-size: 13px; font-weight: 600; color: var(--c-text-muted); min-width: 0; }
.th.active { color: var(--c-primary); }
.th.check, .td.check { padding-left: 0; }
.th.check input, .td.check input { width: 17px; height: 17px; accent-color: var(--c-primary); cursor: pointer; }
.th.actionshead { text-align: right; }
.thbtn { all: unset; cursor: pointer; display: flex; align-items: center; gap: 2px; max-width: 100%; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.caret { font-size: 10px; opacity: .6; }
.tr { padding: 0 12px; border-bottom: 1px solid var(--c-border); }
.tr:last-child { border-bottom: 0; }
.tr:hover { background: var(--c-surface-alt); }
.td { padding: 9px 2px; min-width: 0; }
.td.order .title { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.td.amount { text-align: right; white-space: nowrap; }
.td.actions { display: flex; gap: 4px; justify-content: flex-end; }
/* phones: the table scrolls sideways, but Actions stays pinned so View/Edit/Delete are always reachable */
.td.actions, .th.actionshead { position: sticky; right: 0; background: var(--c-surface); z-index: 1; }
.thead .th.actionshead { background: var(--c-surface-alt); }
.tr:hover .td.actions { background: var(--c-surface-alt); }
.badge.sm { font-size: 10px; padding: 1px 6px; }

/* ---------- filter popovers: same scrim + floating panel idiom as the notification bell ---------- */
.filter-scrim { position: fixed; inset: 0; z-index: 39; }
.filter-panel {
  position: absolute; top: 100%; left: 0; margin-top: 6px; z-index: 40; min-width: 190px;
  background: var(--c-surface); border: 1px solid var(--c-border); border-radius: 10px; box-shadow: 0 8px 24px var(--c-shadow);
  padding: 6px; display: flex; flex-direction: column; gap: 2px;
}
.opt { all: unset; cursor: pointer; padding: 7px 10px; border-radius: 6px; font-size: 13px; font-weight: 500; color: var(--c-text); }
.opt:hover { background: var(--c-hover); }
.opt.active { background: var(--c-primary); color: var(--c-on-primary); }
.filter-panel.rightend { left: auto; right: 0; } /* near the table's right edge: open leftward so it never covers the Actions column */
.searchpanel, .amountpanel { padding: 10px; gap: 8px; }
.amountpanel .field, .amountpanel label { display: flex; flex-direction: column; gap: 4px; }

.pager { display: flex; align-items: center; gap: 10px; padding: 10px 2px 0; }

.kot { border: 1px solid var(--c-border); border-radius: 10px; padding: 8px 10px; display: flex; flex-direction: column; gap: 4px; }
.it { font-size: 14px; }
.void { text-decoration: line-through; color: var(--c-text-faint); }
.changed { border-left: 3px solid var(--c-primary); padding-left: 9px; }
</style>
