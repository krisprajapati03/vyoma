<script setup>
// The restaurant's own Razorpay keys. The secret goes to the server once and is never shown again.
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'

const toast = useToast()
const gw = ref(null)
const id = ref('')
const secret = ref('')
const busy = ref(false)

async function load() { try { gw.value = await api('/outlet/gateway') } catch (e) { toast.error(e.message) } }
onMounted(load)

async function run(options, text) {
  busy.value = true
  try { await api('/outlet/gateway', options); id.value = ''; secret.value = ''; toast.ok(text); await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const connect = () => run({ method: 'PUT', body: { key_id: id.value, key_secret: secret.value } }, 'Online payment is on')
const disconnect = () => { if (confirm('Stop online payment? Guests will pay by UPI ID or at the counter.')) run({ method: 'DELETE' }, 'Online payment is off') }
</script>

<template>
  <div v-if="gw" class="card pad stack">
    <h2>Online payment on the QR menu</h2>
    <p class="hint">Connect your own Razorpay account. The money goes straight to you, and a paid order reaches the kitchen by itself. Without it, guests pay to your UPI ID or at the counter and the cashier confirms each payment.</p>
    <template v-if="gw.connected">
      <div class="row wrap">
        <span class="grow"><b>Connected</b> <span class="badge">{{ gw.key_id.startsWith('rzp_live_') ? 'Live' : 'Test mode, no real money' }}</span><br /><span class="small muted">{{ gw.key_id }}</span></span>
        <button type="button" class="btn btn-outline" :disabled="busy" @click="disconnect">Disconnect</button>
      </div>
    </template>
    <form v-else class="form-grid" autocomplete="off" @submit.prevent="connect">
      <p v-if="gw.needs_reentry" class="hint field full"><b>The saved keys can no longer be read. Please enter them again.</b></p>
      <label class="field"><span class="label">Key ID</span><input class="input" v-model="id" placeholder="rzp_live_..." autocapitalize="off" autocomplete="off" required /></label>
      <label class="field"><span class="label">Key Secret</span><input class="input" type="password" v-model="secret" autocomplete="new-password" required /></label>
      <div class="field full"><button class="btn" :disabled="busy">Connect Razorpay</button><span class="hint">Razorpay dashboard → Account &amp; Settings → API keys. Start with test keys (rzp_test_...).</span></div>
    </form>
  </div>
</template>
