<script setup>
import { ref, onMounted, watch } from 'vue'
import { api } from '@shared/api/client'
import { fmtDateTime } from '@/lib/format'

const PAGE = 50
const items = ref([])
const total = ref(0)
const staff = ref([])
const loading = ref(true)
const error = ref('')
const open = ref('')

const q = ref('')
const user = ref('')
const entity = ref('')
const from = ref('')
const to = ref('')
const offset = ref(0)

let timer
watch([q, user, entity, from, to], () => { offset.value = 0; clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams({ limit: PAGE, offset: offset.value })
    if (q.value.trim()) p.set('q', q.value.trim())
    if (user.value) p.set('user_id', user.value)
    if (entity.value) p.set('entity', entity.value)
    if (from.value) p.set('from', from.value)
    if (to.value) p.set('to', to.value)
    const res = await api('/crm/audit?' + p)
    items.value = res.items
    total.value = res.total
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(async () => {
  load()
  try { staff.value = await api('/crm/staff-options') } catch { /* optional */ }
})
const page = (dir) => { offset.value = Math.max(0, offset.value + dir * PAGE); load() }
const pretty = (m) => JSON.stringify(m, null, 2)
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Audit log</h1><button class="btn btn-outline btn-sm" :disabled="loading" @click="load">Refresh</button></div>

    <div class="card pad filters">
      <input v-model="q" class="input" type="search" placeholder="Search action, id or details" />
      <select v-model="user" class="input" aria-label="Who">
        <option value="">Everyone</option><option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option>
      </select>
      <select v-model="entity" class="input" aria-label="What">
        <option value="">Everything</option>
        <option v-for="e in ['lead', 'brand', 'outlet', 'plan', 'subscription', 'invoice', 'ticket', 'user', 'crm_user']" :key="e" :value="e">{{ e }}</option>
      </select>
      <label class="field"><span class="small muted">From</span><input v-model="from" class="input" type="date" /></label>
      <label class="field"><span class="small muted">To</span><input v-model="to" class="input" type="date" /></label>
    </div>

    <div class="card">
      <p v-if="loading && !items.length" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!items.length" class="empty">No entries match.</p>
      <div v-else class="list">
        <div v-for="a in items" :key="a.id" class="list-row col" @click="open = open === a.id ? '' : a.id">
          <div class="top">
            <div class="grow">
              <div class="title mono">{{ a.action }}</div>
              <div class="small muted">{{ a.user }} · {{ fmtDateTime(a.created_at) }}</div>
            </div>
            <span v-if="a.entity" class="badge">{{ a.entity }}</span>
          </div>
          <pre v-if="open === a.id" class="meta">{{ a.entity_id ? 'id: ' + a.entity_id + '\n' : '' }}{{ a.meta ? pretty(a.meta) : 'no details' }}</pre>
        </div>
      </div>
      <div v-if="total > PAGE" class="row pager">
        <button class="btn btn-outline btn-sm" :disabled="offset === 0 || loading" @click="page(-1)">Newer</button>
        <span class="muted small">{{ offset + 1 }} to {{ Math.min(offset + PAGE, total) }} of {{ total }}</span>
        <button class="btn btn-outline btn-sm" :disabled="offset + PAGE >= total || loading" @click="page(1)">Older</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1.4fr 1fr 1fr 1fr 1fr; gap: 10px; align-items: end; }
.col { flex-direction: column; align-items: stretch; gap: 8px; cursor: pointer; }
.top { display: flex; gap: 12px; align-items: center; }
.mono { font-family: ui-monospace, Consolas, monospace; font-size: 13px; }
.meta { margin: 0; padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; background: var(--c-surface-alt); font-size: 12px; white-space: pre-wrap; word-break: break-word; overflow-x: auto; }
.pager { justify-content: space-between; padding: 12px 16px; border-top: 1px solid var(--c-border); }
@media (max-width: 860px) { .filters { grid-template-columns: 1fr 1fr; } }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
