<script setup>
// Manager / owner: paid QR orders and "order ready", live in the app and (when turned on) as phone notifications.
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { api } from '@shared/api/client'
import { openStream, beep } from '@shared/api/stream'
import { enablePush, disablePush, pushPermission } from '@shared/api/push'
import { useToast } from '@shared/stores/toast'

const toast = useToast()
const open = ref(false)
const items = ref([])
const unread = computed(() => items.value.filter((n) => !n.read).length)
const phone = ref(pushPermission()) // default | granted | denied | unsupported
const subscribed = ref(false)
const busy = ref(false)
let endpoint = '' // of this phone, needed to turn it off at sign out

async function load() { try { items.value = await api('/notifications') } catch { /* the bell is optional */ } }
async function readAll() {
  items.value = items.value.map((n) => ({ ...n, read: true }))
  try { await api('/notifications/read', { method: 'POST', body: { ids: [] } }) } catch { /* ignore */ }
}
async function phoneOn(quiet) {
  busy.value = true
  try {
    const { key } = await api('/push/key')
    phone.value = await enablePush(key, async (sub) => { await api('/push/subscribe', { method: 'POST', body: sub }); endpoint = sub.endpoint })
    subscribed.value = phone.value === 'granted'
    if (subscribed.value) { remember(true); if (!quiet) toast.ok('This phone will now get notifications') }
  } catch (e) { if (!quiet) toast.error('Notifications could not be turned on. ' + e.message) } finally { busy.value = false }
}
const remember = (on) => { try { on ? localStorage.setItem('admin_push', '1') : localStorage.removeItem('admin_push') } catch { /* ignore */ } }
const wanted = () => { try { return localStorage.getItem('admin_push') === '1' } catch { return false } }

/** Signing out: this phone must stop getting the restaurant's notifications. Called while the session still exists. */
function forget() {
  if (endpoint) api('/push/unsubscribe', { method: 'POST', body: { endpoint } }).catch(() => {})
  remember(false)
  disablePush().catch(() => {})
}
async function phoneOff() { forget(); endpoint = ''; subscribed.value = false; toast.ok('Notifications are off on this phone') }
defineExpose({ forget })

let stop
onMounted(() => {
  load()
  if (phone.value === 'granted' && wanted()) phoneOn(true)
  let was = false
  stop = openStream((ev) => {
    if (ev.type !== 'notification') return
    items.value = [{ ...ev.data, read: false }, ...items.value].slice(0, 50)
    toast.show(ev.data.title, 'info', 6000)
    beep()
  }, (up) => { if (up && was) load(); was ||= up })
})
onBeforeUnmount(() => stop?.())

const ago = (iso) => { const m = Math.max(0, Math.round((Date.now() - new Date(iso)) / 60000)); return m < 1 ? 'now' : m < 60 ? `${m} min ago` : `${Math.round(m / 60)} h ago` }
</script>

<template>
  <div class="bell">
    <button class="btn btn-ghost btn-sm" :aria-label="unread ? `Notifications, ${unread} new` : 'Notifications'" @click="open = !open; open && load()">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9M13.7 21a2 2 0 0 1-3.4 0" /></svg>
      <span v-if="unread" class="count">{{ unread > 9 ? '9+' : unread }}</span>
    </button>
    <template v-if="open">
      <div class="scrim" @click="open = false" />
      <div class="panel card">
        <div class="row head"><h3 class="grow">Notifications</h3><button class="btn btn-ghost btn-sm" :disabled="!unread" @click="readAll">Mark all read</button></div>
        <div class="phone">
          <template v-if="subscribed"><span class="grow small"><b>Phone notifications are on</b> for this device, also when the app is closed.</span><button class="btn btn-outline btn-sm" @click="phoneOff">Turn off</button></template>
          <span v-else-if="phone === 'denied'" class="small">Notifications are blocked. Allow them for this site in your browser settings.</span>
          <span v-else-if="phone === 'unsupported'" class="small">To get phone notifications, open this app over https. On an iPhone, first use Share → Add to Home Screen.</span>
          <template v-else><span class="grow small">Get new paid orders and "order ready" on this phone, even when the app is closed.</span><button class="btn btn-sm" :disabled="busy" @click="phoneOn(false)">Turn on</button></template>
        </div>
        <p v-if="!items.length" class="empty">Nothing yet</p>
        <div v-for="n in items" :key="n.id" class="item" :class="{ unread: !n.read }">
          <div class="bold">{{ n.title }}</div>
          <div v-if="n.body" class="small muted">{{ n.body }}</div>
          <div class="small faint">{{ ago(n.created_at) }}</div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.bell { position: relative; }
.bell > .btn { min-width: 40px; min-height: 40px; }
.count { position: absolute; top: -2px; right: -2px; min-width: 20px; height: 20px; padding: 0 4px; border-radius: 99px; display: grid; place-items: center; font-size: 11px; font-weight: 600; background: var(--c-active); color: var(--c-on-active); }
.scrim { position: fixed; inset: 0; z-index: 70; }
.panel { position: fixed; z-index: 71; top: 56px; right: 12px; width: min(380px, calc(100vw - 24px)); max-height: 75dvh; overflow: auto; white-space: normal; box-shadow: 0 8px 24px var(--c-shadow); }
.head { padding: 12px; border-bottom: 1px solid var(--c-border); position: sticky; top: 0; background: var(--c-surface); }
.phone { display: flex; align-items: center; gap: 12px; padding: 12px; background: var(--c-surface-alt); border-bottom: 1px solid var(--c-border); }
.phone .btn { min-height: 40px; }
.item { padding: 12px; border-bottom: 1px solid var(--c-border); }
.item.unread { background: var(--c-surface-alt); border-left: 4px solid var(--c-primary); }
</style>
