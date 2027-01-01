<script setup>
// "Tell me when it is ready": a real phone notification, also with the phone locked.
import { ref, computed, onMounted } from 'vue'
import { BellRing, Bell } from '@lucide/vue'
import { api } from '@shared/api/client'
import { enablePush, pushPermission } from '@shared/api/push'
import { useToast } from '@shared/stores/toast'

const props = defineProps({ pushKey: { type: String, default: '' } })
const toast = useToast()
const state = ref(props.pushKey ? pushPermission() : 'unsupported')
const done = ref(false)
const busy = ref(false)

async function turnOn(quiet) {
  busy.value = true
  try {
    state.value = await enablePush(props.pushKey, (sub) => api('/qr/push', { method: 'POST', body: sub, auth: false }))
    done.value = state.value === 'granted'
  } catch (e) { if (!quiet) toast.error('Notifications could not be turned on. ' + e.message) } finally { busy.value = false }
}
// allowed before: link this phone to today's table without asking again
onMounted(() => { if (state.value === 'granted') turnOn(true) })
const say = computed(() => {
  if (done.value) return ['Alerts are on', 'We will notify this phone when your food is ready']
  if (state.value === 'denied') return ['Keep this page open', 'Notifications are blocked in this browser, but this page rings when your food is ready']
  if (state.value === 'unsupported') return ['Keep this page open', 'It rings when your food is ready']
  return ['Tell me when it is ready', 'Works with the phone locked']
})
</script>

<template>
  <div class="notify kard" role="status">
    <span class="ibox"><BellRing v-if="done" :size="22" /><Bell v-else :size="22" /></span>
    <span class="grow"><b>{{ say[0] }}</b><small>{{ say[1] }}</small></span>
    <button v-if="!done && !['denied', 'unsupported'].includes(state)" class="btn btn-soft btn-sm" :disabled="busy" @click="turnOn(false)">Turn on</button>
  </div>
</template>

<style scoped>
.notify { display: flex; align-items: center; gap: 14px; padding: 14px 16px; }
b { display: block; }
small { display: block; font-size: 13px; color: var(--c-text-muted); }
.btn { flex-shrink: 0; }
</style>
