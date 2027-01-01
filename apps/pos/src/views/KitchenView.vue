<script setup>
// Kitchen display: new orders appear by themselves (live), with a timer on every ticket.
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { lineQty } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { getPrintSettings, printKot } from '@shared/print/agent'
import { useAuth } from '@/stores/auth'
import { onLive } from '@/stores/live'

const toast = useToast()
const auth = useAuth()
const tickets = ref([])
const printed = new Set()   // KOTs already sent to the printer from this screen (never print twice)
let firstLoad = true
const loading = ref(true)
const now = ref(Date.now())
const col = ref('new')   // phone: which column is shown

async function load() {
  try {
    tickets.value = await api('/kitchen/tickets')
    autoPrint()
  } catch (e) { if (loading.value) toast.error(e.message) } finally { loading.value = false }
}
// Print settings > "Print KOTs automatically": the kitchen computer prints a KOT the moment it arrives.
// Tickets already there when the screen opens are marked as printed, so opening the screen never reprints old ones.
async function autoPrint() {
  const s = getPrintSettings()
  const fresh = tickets.value.filter((t) => t.status === 'new' && !printed.has(t.id))
  fresh.forEach((t) => printed.add(t.id))
  if (firstLoad) { firstLoad = false; return }
  if (!s.enabled || !s.autoPrintKot) return
  for (const t of fresh) {
    const r = await printKot(t, { label: t.label, outletName: auth.outlet?.name || '', orderType: t.order_type })
    if (!r.ok) toast.error('KOT #' + t.no + ' did not print: ' + r.error)
  }
}
async function move(t, status) {
  const before = t.status
  t.status = status // instant feedback
  try { await api(`/kots/${t.id}/status`, { method: 'PUT', body: { status } }) }
  catch (e) { t.status = before; toast.error(e.message); load() }
}

const columns = [
  { key: 'new', title: 'New', next: 'preparing', action: 'Start cooking' },
  { key: 'preparing', title: 'Cooking', next: 'ready', action: 'Ready' },
  { key: 'ready', title: 'Ready', next: null, action: '' },
]
const by = (k) => tickets.value.filter((t) => t.status === k)
const mins = (iso) => Math.max(0, Math.round((now.value - new Date(iso).getTime()) / 60000))
const late = (t) => t.status !== 'ready' && mins(t.created_at) >= 15
const count = computed(() => Object.fromEntries(columns.map((c) => [c.key, by(c.key).length])))

const offs = []
let timer, poll
onMounted(() => {
  load()
  for (const t of ['kot.updated', 'notification', 'resync']) offs.push(onLive(t, load))
  timer = setInterval(() => { now.value = Date.now() }, 20000)
  poll = setInterval(load, 30000) // safety net if a live event is ever missed
})
onBeforeUnmount(() => { offs.forEach((f) => f()); clearInterval(timer); clearInterval(poll) })
</script>

<template>
  <div class="kds">
    <div class="tabs">
      <button v-for="c in columns" :key="c.key" :class="{ on: col === c.key }" @click="col = c.key">{{ c.title }} <span class="badge">{{ count[c.key] }}</span></button>
    </div>

    <p v-if="loading" class="empty">Loading</p>
    <div v-else class="cols">
      <section v-for="c in columns" :key="c.key" class="col" :class="{ show: col === c.key }">
        <h2 class="ch">{{ c.title }} <span class="badge">{{ count[c.key] }}</span></h2>
        <p v-if="!by(c.key).length" class="muted empty">Nothing here</p>
        <article v-for="t in by(c.key)" :key="t.id" class="card tk" :class="{ late: late(t) }">
          <div class="row">
            <strong class="grow lbl">{{ t.label }}</strong>
            <span class="badge" v-if="t.source === 'qr'">QR</span>
            <span class="badge solid" v-if="t.paid">Paid</span>
            <span class="mins" :class="{ bold: late(t) }">{{ mins(t.created_at) }} min</span>
          </div>
          <div class="small muted">KOT #{{ t.no }}</div>
          <ul class="items">
            <li v-for="i in t.items" :key="i.id" :class="{ void: i.status === 'void' }">
              <b>{{ lineQty(i) }}</b> {{ i.name }}
              <div v-if="lineExtras(i)" class="extras">{{ lineExtras(i) }}</div>
              <div v-if="i.note" class="note">“{{ i.note }}”</div>
              <span v-if="i.status === 'void'" class="small"> (cancelled)</span>
            </li>
          </ul>
          <div class="row btns">
            <button v-if="c.key === 'preparing'" class="btn btn-outline" @click="move(t, 'new')">Back</button>
            <button v-if="c.key === 'ready'" class="btn btn-outline" @click="move(t, 'preparing')">Undo</button>
            <button v-if="c.next" class="btn grow" @click="move(t, c.next)">{{ c.action }}</button>
            <button v-else-if="t.paid" class="btn grow" @click="move(t, 'served')">Handed over</button>
            <span v-else class="small muted grow">Waiting for the waiter to serve</span>
          </div>
        </article>
      </section>
    </div>
  </div>
</template>

<style scoped>
.kds { padding: 12px; height: 100%; display: flex; flex-direction: column; gap: 12px; }
.tabs { display: none; }
.cols { display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; flex: 1; min-height: 0; }
.col { display: flex; flex-direction: column; gap: 12px; overflow: auto; min-height: 0; padding-bottom: 20px; }
.ch { position: sticky; top: 0; background: var(--c-bg); padding: 4px 0; }
.tk { padding: 12px; display: flex; flex-direction: column; gap: 8px; }
.tk.late { border: 3px solid var(--c-text); }
.lbl { font-size: 18px; }
.mins { white-space: nowrap; }
.items { margin: 4px 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 8px; font-size: 16px; }
.extras { font-size: 14px; color: var(--c-text-muted); }
.note { font-size: 13px; color: var(--c-text-muted); font-style: italic; }
.void { text-decoration: line-through; color: var(--c-text-faint); }
.btns .btn { min-height: 48px; font-size: 15px; }

@media (max-width: 800px) {
  .tabs { display: grid; grid-template-columns: repeat(3, 1fr); gap: 4px; background: var(--c-secondary); padding: 4px; border-radius: 10px; }
  .tabs button { border: 0; background: transparent; padding: 12px 4px; border-radius: 8px; font-weight: 600; cursor: pointer; min-height: 44px; color: var(--c-on-secondary); }
  .tabs button.on { background: var(--c-active); color: var(--c-on-active); }
  .tabs .on .badge { background: transparent; color: inherit; border-color: currentColor; }
  .cols { grid-template-columns: 1fr; }
  .col { display: none; }
  .col.show { display: flex; }
  .ch { display: none; }
}
</style>
