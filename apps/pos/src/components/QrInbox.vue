<script setup>
// Customers scan the table QR. Pay first: the cashier confirms UPI / counter payments here and staff hand over paid orders.
// Pay later: staff approve the guest here, then accept the orders they place.
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import { lineExtras } from '@shared/api/lineText'
import { formatINR } from '@shared/api/money'
import { useAuth } from '@/stores/auth'
import { onLive } from '@/stores/live'

const toast = useToast()
const auth = useAuth()
const cashier = computed(() => auth.can('bill.generate'))
const payments = ref([])  // guests who pay by UPI id or at the counter
const serve = ref([])     // paid orders the kitchen has finished
const open = ref(false)
const sessions = ref([])
const pending = ref([])   // QR orders waiting for approval
const busy = ref(false)

const waiting = computed(() => sessions.value.filter((s) => s.status === 'pending').length + pending.value.length + payments.value.length + serve.value.length)

async function load() {
  try {
    let tickets
    ;[sessions.value, pending.value, payments.value, tickets] = await Promise.all([api('/qr/sessions'), api('/kitchen/tickets?pending=1'), cashier.value ? api('/qr/checkouts') : [], api('/kitchen/tickets')])
    serve.value = tickets.filter((t) => t.paid && t.status === 'ready')
  } catch { /* shown next refresh */ }
}

async function act(path, okText, method = 'POST', body) {
  busy.value = true
  try { await api(path, { method, body }); if (okText) toast.ok(okText); await load() }
  catch (e) { toast.error(e.message); await load() } finally { busy.value = false }
}

const received = (p, how) => act(`/qr/checkouts/${p.id}/confirm`, 'Sent to the kitchen', 'POST', { method: how })
const notReceived = (p) => { if (confirm(`No payment of ${formatINR(p.amount)} from Table ${p.table_name}? The order will not be cooked.`)) act(`/qr/checkouts/${p.id}/reject`, 'Declined') }

const offs = []
onMounted(() => {
  load()
  for (const t of ['qr.updated', 'table.updated', 'kot.updated', 'notification', 'resync']) offs.push(onLive(t, load))
})
onBeforeUnmount(() => offs.forEach((f) => f()))
</script>

<template>
  <button class="btn btn-outline btn-sm" @click="open = true; load()">
    QR<span class="qr-long"> guests</span> <span v-if="waiting" class="badge solid">{{ waiting }}</span>
  </button>

  <Modal v-if="open" title="QR guests" wide @close="open = false">
    <div class="stack">
      <section v-if="payments.length" class="stack">
        <h3>Payments to confirm</h3>
        <div v-for="p in payments" :key="p.id" class="card pad stack">
          <div class="row"><strong class="grow">Table {{ p.table_name }}<span v-if="p.guest_name" class="muted"> · {{ p.guest_name }}</span></strong><strong class="amt">{{ formatINR(p.amount) }}</strong></div>
          <div class="small">{{ p.method === 'counter' ? 'Pays at the counter' : p.claimed ? 'Says it is paid by UPI. Check your UPI app first' : 'Is paying by UPI now' }}</div>
          <div class="small muted">{{ p.items.map((i) => i.qty + ' × ' + i.name + (lineExtras(i) ? ' (' + lineExtras(i) + ')' : '')).join(', ') }}</div>
          <div class="row wrap">
            <button class="btn btn-outline btn-sm tall" :disabled="busy" @click="notReceived(p)">Not received</button>
            <template v-if="p.method === 'counter'">
              <button class="btn btn-sm tall grow" :disabled="busy" @click="received(p, 'cash')">Cash received</button>
              <button class="btn btn-sm tall grow" :disabled="busy" @click="received(p, 'card')">Card</button>
            </template>
            <button class="btn btn-sm tall grow" :disabled="busy" @click="received(p, 'upi')">{{ p.method === 'counter' ? 'UPI' : 'UPI received' }}</button>
          </div>
        </div>
      </section>

      <section v-if="serve.length" class="stack">
        <h3>Ready to serve (already paid)</h3>
        <div v-for="t in serve" :key="t.id" class="card pad row">
          <div class="grow"><strong>{{ t.label }}</strong><div class="small muted">KOT #{{ t.no }} · {{ t.items.map((i) => i.qty + ' × ' + i.name).join(', ') }}</div></div>
          <button v-if="auth.can('order.create')" class="btn btn-sm tall" :disabled="busy" @click="act(`/kots/${t.id}/status`, 'Served', 'PUT', { status: 'served' })">Mark served</button>
        </div>
      </section>

      <section v-if="pending.length || (!payments.length && !serve.length)" class="stack">
        <h3>Orders waiting for you</h3>
        <p v-if="!pending.length" class="muted small">No QR orders waiting</p>
        <div v-for="t in pending" :key="t.id" class="card pad stack">
          <div class="row"><strong class="grow">{{ t.label }}</strong><span class="badge">QR order</span></div>
          <div v-for="i in t.items" :key="i.id" class="small">{{ i.qty }} × {{ i.name }}<span v-if="lineExtras(i)" class="muted"> · {{ lineExtras(i) }}</span><span v-if="i.note" class="muted"> ({{ i.note }})</span></div>
          <div class="row">
            <button class="btn btn-outline btn-sm" :disabled="busy" @click="act(`/kots/${t.id}/reject`, 'Declined')">Decline</button>
            <button class="btn btn-sm grow" :disabled="busy" @click="act(`/kots/${t.id}/approve`, 'Sent to the kitchen')">Accept and send to kitchen</button>
          </div>
        </div>
      </section>

      <section class="stack">
        <h3>Guests at tables</h3>
        <p v-if="!sessions.length" class="muted small">No guests are using the QR right now</p>
        <div v-for="s in sessions" :key="s.id" class="card pad stack">
          <div class="row wrap">
            <strong class="grow">Table {{ s.table_name }}<span v-if="s.guest_name" class="muted"> · {{ s.guest_name }}</span></strong>
            <span class="badge" :class="{ solid: s.status === 'pending' }">{{ s.status === 'pending' ? 'Wants to order' : 'Ordering' }}</span>
          </div>
          <div v-if="s.table_pin" class="small">
            Table PIN for friends: <b class="pin">{{ s.table_pin }}</b> · {{ s.devices }} phone(s)
          </div>
          <div class="row">
            <template v-if="s.status === 'pending'">
              <button class="btn btn-outline btn-sm" :disabled="busy" @click="act(`/qr/sessions/${s.id}/reject`)">Reject</button>
              <button class="btn btn-sm grow" :disabled="busy" @click="act(`/qr/sessions/${s.id}/approve`, 'Guest approved')">Approve guest</button>
            </template>
            <button v-else class="btn btn-ghost btn-sm" :disabled="busy" @click="act(`/qr/sessions/${s.id}/close`, 'Session ended')">End session</button>
          </div>
        </div>
      </section>
    </div>
  </Modal>
</template>

<style scoped>
.tall { min-height: 40px; }
.amt { font-size: 18px; }
.pin { font-size: 18px; letter-spacing: 3px; }
</style>
