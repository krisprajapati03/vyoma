<script setup>
// Loads one report for the shared date range and shows loading / error / empty states + the CSV button.
import { ref, watch } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { downloadCsv, fmtRange } from './reportUtil'

const props = defineProps({
  path: { type: String, required: true },
  from: { type: String, required: true },
  to: { type: String, required: true },
  isEmpty: { type: Function, default: () => false },
  emptyText: { type: String, default: 'No paid bills in this period. Try another date range.' },
  extra: { type: Object, default: () => ({}) }, // more filters for this report, e.g. { mode: 'cash' }
})
const toast = useToast()
const data = ref(null)
const loading = ref(true)
const error = ref('')
const downloading = ref(false)
let seq = 0

async function load() {
  const my = ++seq
  loading.value = true
  error.value = ''
  try {
    const d = await api(`${props.path}?${new URLSearchParams({ from: props.from, to: props.to, ...props.extra })}`)
    if (my === seq) data.value = d
  } catch (e) {
    if (my === seq) { error.value = e.message; data.value = null }
  } finally {
    if (my === seq) loading.value = false
  }
}
watch(() => [props.path, props.from, props.to, JSON.stringify(props.extra)], load, { immediate: true })

async function csv() {
  downloading.value = true
  try { await downloadCsv(props.path, { from: props.from, to: props.to, ...props.extra }) } catch (e) { toast.error(e.message) } finally { downloading.value = false }
}
</script>

<template>
  <div class="stack">
    <div class="row wrap head">
      <span class="muted small">{{ fmtRange(from, to) }} (India time)</span>
      <span class="spacer" />
      <button class="btn btn-outline btn-sm" :disabled="downloading || loading || !!error" @click="csv">{{ downloading ? 'Preparing...' : 'Download CSV' }}</button>
    </div>
    <p v-if="loading && !data" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack">
      <p class="error-text">{{ error }}</p>
      <div><button class="btn btn-outline btn-sm" @click="load">Try again</button></div>
    </div>
    <div v-else-if="data && isEmpty(data)" class="card empty">{{ emptyText }}</div>
    <div v-else-if="data" class="stack" :class="{ busy: loading }"><slot :data="data" /></div>
  </div>
</template>

<style scoped>
.head { min-height: 32px; }
.busy { opacity: .55; transition: opacity .15s; }
</style>
