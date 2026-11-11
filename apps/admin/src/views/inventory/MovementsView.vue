<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { num, dateTime } from './util'

const rows = ref([])
const materials = ref([])
const loading = ref(true)
const error = ref('')
const more = ref(false)
const f = ref({ material_id: '', type: '', from: '', to: '' })
const PAGE = 50
const TYPES = ['purchase', 'sale', 'wastage', 'adjustment', 'opening']

async function load(append = false) {
  loading.value = true
  error.value = ''
  try {
    const qs = new URLSearchParams({ limit: String(PAGE), offset: String(append ? rows.value.length : 0) })
    for (const k of ['material_id', 'type', 'from', 'to']) if (f.value[k]) qs.set(k, f.value[k])
    const r = await api(`/stock/movements?${qs}`)
    rows.value = append ? rows.value.concat(r) : r
    more.value = r.length === PAGE
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(async () => {
  try { materials.value = await api('/stock/materials') } catch { /* filter list is optional */ }
  load()
})
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Stock history</h1></div>

    <div class="card pad filters">
      <select class="input" v-model="f.material_id" @change="load()"><option value="">All materials</option><option v-for="m in materials" :key="m.id" :value="m.id">{{ m.name }}</option></select>
      <select class="input" v-model="f.type" @change="load()"><option value="">All types</option><option v-for="t in TYPES" :key="t" :value="t">{{ t }}</option></select>
      <input class="input" type="date" v-model="f.from" aria-label="From date" @change="load()" />
      <input class="input" type="date" v-model="f.to" aria-label="To date" @change="load()" />
    </div>

    <p v-if="loading && !rows.length" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><p class="error-text">{{ error }}</p><button class="btn btn-outline" @click="load()">Try again</button></div>
    <div v-else-if="!rows.length" class="card empty">No stock movements match.</div>
    <div v-else class="card">
      <div v-for="m in rows" :key="m.id" class="list-row">
        <div class="grow">
          <div class="title">{{ m.material_name }} <span class="badge">{{ m.type }}</span></div>
          <div class="small muted">{{ dateTime(m.created_at) }}<template v-if="m.reason"> · {{ m.reason }}</template><template v-if="m.created_by"> · {{ m.created_by }}</template>
            <template v-if="m.ref_type === 'order'"> · from a paid bill</template></div>
        </div>
        <div class="right">
          <div class="bold">{{ m.quantity > 0 ? '+' : '' }}{{ num(m.quantity) }} {{ m.unit }}</div>
          <div class="small" :class="m.balance_after < 0 ? 'bold' : 'muted'">balance {{ num(m.balance_after) }}{{ m.balance_after < 0 ? ' (below zero)' : '' }}</div>
        </div>
      </div>
    </div>
    <div v-if="more" class="row" style="justify-content:center"><button class="btn btn-outline" :disabled="loading" @click="load(true)">Load more</button></div>
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 10px; }
</style>
