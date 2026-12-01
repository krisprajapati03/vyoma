<script setup>
// Customers scan the table QR: staff approve the guest here, then accept the orders they place.
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import { lineExtras } from '@shared/api/lineText'
import { onLive } from '@/stores/live'

const toast = useToast()
const open = ref(false)
const sessions = ref([])
const pending = ref([])   // QR orders waiting for approval
const busy = ref(false)

const waiting = computed(() => sessions.value.filter((s) => s.status === 'pending').length + pending.value.length)

async function load() {
  try {
    ;[sessions.value, pending.value] = await Promise.all([api('/qr/sessions'), api('/kitchen/tickets?pending=1')])
  } catch { /* shown next refresh */ }
}

async function act(path, okText) {
  busy.value = true
  try { await api(path, { method: 'POST' }); if (okText) toast.ok(okText); await load() }
  catch (e) { toast.error(e.message); await load() } finally { busy.value = false }
}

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
      <section class="stack">
        <h3>Orders waiting for you</h3>
        <p v-if="!pending.length" class="muted small">No QR orders waiting.</p>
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
        <p v-if="!sessions.length" class="muted small">No guests are using the QR right now.</p>
        <div v-for="s in sessions" :key="s.id" class="card pad stack">
          <div class="row wrap">
            <strong class="grow">Table {{ s.table_name }}<span v-if="s.guest_name" class="muted"> · {{ s.guest_name }}</span></strong>
            <span class="badge" :class="{ solid: s.status === 'pending' }">{{ s.status === 'pending' ? 'Wants to order' : 'Ordering' }}</span>
          </div>
          <div v-if="s.status === 'active'" class="small">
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
.pin { font-size: 18px; letter-spacing: 3px; }
</style>
