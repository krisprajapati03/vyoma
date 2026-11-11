<script setup>
// Open the cash drawer shift (opening cash) or close it (count the cash, see the difference).
import { ref, computed } from 'vue'
import { useShift } from '@/stores/shift'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise } from '@shared/api/money'
import Modal from '@shared/ui/Modal.vue'

const emit = defineEmits(['close'])
const shift = useShift()
const toast = useToast()
const amount = ref('')
const busy = ref(false)
const summary = ref(null) // shown after closing

const s = computed(() => shift.shift)
const diff = computed(() => (amount.value === '' || !s.value ? null : toPaise(amount.value) - s.value.expected_cash))

async function submit() {
  busy.value = true
  try {
    if (s.value) summary.value = await shift.close(toPaise(amount.value || 0))
    else { await shift.open(toPaise(amount.value || 0)); toast.ok('Shift opened'); emit('close') }
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <Modal :title="summary ? 'Shift closed' : s ? 'Close shift' : 'Open shift'" @close="emit('close')">
    <div v-if="summary" class="stack">
      <div class="tr"><span>Opening cash</span><b>{{ formatINR(summary.opening_cash) }}</b></div>
      <div class="tr"><span>Cash sales</span><b>{{ formatINR(summary.cash_sales) }}</b></div>
      <div class="tr"><span>Expected in drawer</span><b>{{ formatINR(summary.expected_cash) }}</b></div>
      <div class="tr"><span>Counted</span><b>{{ formatINR(summary.closing_cash) }}</b></div>
      <div class="tr big"><span>Difference</span><b>{{ formatINR(summary.difference) }}</b></div>
      <hr />
      <div class="tr small muted"><span>UPI</span><span>{{ formatINR(summary.upi_sales) }}</span></div>
      <div class="tr small muted"><span>Card</span><span>{{ formatINR(summary.card_sales) }}</span></div>
      <div class="tr small muted"><span>Bills</span><span>{{ summary.bills }}</span></div>
    </div>

    <form v-else id="shiftform" class="stack" @submit.prevent="submit">
      <template v-if="s">
        <div class="tr"><span>Opened with</span><b>{{ formatINR(s.opening_cash) }}</b></div>
        <div class="tr"><span>Cash sales so far</span><b>{{ formatINR(s.cash_sales) }}</b></div>
        <div class="tr big"><span>Should be in the drawer</span><b>{{ formatINR(s.expected_cash) }}</b></div>
      </template>
      <label class="field"><span class="label">{{ s ? 'Cash you counted (₹)' : 'Cash in the drawer now (₹)' }}</span>
        <input class="input" type="number" min="0" step="0.01" inputmode="decimal" v-model="amount" required autofocus />
      </label>
      <p v-if="diff != null" class="small" :class="{ bold: diff !== 0 }">
        {{ diff === 0 ? 'Matches exactly.' : diff > 0 ? `Excess ${formatINR(diff)}` : `Short ${formatINR(-diff)}` }}
      </p>
    </form>

    <template #footer>
      <button v-if="summary" class="btn" @click="emit('close')">Done</button>
      <template v-else>
        <button class="btn btn-outline" @click="emit('close')">Cancel</button>
        <button class="btn" form="shiftform" :disabled="busy">{{ s ? 'Close shift' : 'Open shift' }}</button>
      </template>
    </template>
  </Modal>
</template>

<style scoped>
.tr { display: flex; justify-content: space-between; gap: 12px; }
.big { font-size: 17px; }
</style>
