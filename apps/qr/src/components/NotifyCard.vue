<script setup>
// "Tell me when my order is ready": a real phone notification, also with the phone locked.
import { ref, onMounted } from 'vue'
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
</script>

<template>
  <div class="notify" role="status">
    <BellRing v-if="done" :size="20" /><Bell v-else :size="20" />
    <p v-if="done" class="grow">We will notify this phone when your order is ready.</p>
    <p v-else-if="state === 'denied'" class="grow">Notifications are blocked in this browser. Keep this page open and it will ring when your order is ready.</p>
    <p v-else-if="state === 'unsupported'" class="grow">Keep this page open. It will ring when your order is ready.</p>
    <template v-else>
      <p class="grow">Get a notification when your order is ready, even with the phone locked.</p>
      <button class="btn btn-sm" :disabled="busy" @click="turnOn(false)">Notify me</button>
    </template>
  </div>
</template>

<style scoped>
.notify { display: flex; align-items: center; gap: 12px; padding: 14px 16px; border-radius: 14px; background: var(--qr-tint); font-size: 14px; }
.notify svg { flex-shrink: 0; color: var(--c-accent-ink); }
.grow { flex: 1; min-width: 0; }
.btn { flex-shrink: 0; }
</style>
