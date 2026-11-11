<script setup>
import { ref, onMounted, watch } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { label, fmtDate } from '@/lib/format'

const auth = useAuth()
const brands = ref([])
const loading = ref(true)
const error = ref('')
const q = ref('')
const state = ref('')
const sub = ref('')

let timer
watch([q, state, sub], () => { clearTimeout(timer); timer = setTimeout(load, 250) })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const p = new URLSearchParams()
    if (q.value.trim()) p.set('q', q.value.trim())
    if (state.value) p.set('state', state.value)
    if (sub.value) p.set('sub_status', sub.value)
    brands.value = await api('/crm/brands?' + p)
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Restaurants</h1>
      <router-link v-if="auth.can('onboarding.create')" to="/onboarding" class="btn">+ Onboard restaurant</router-link>
    </div>

    <div class="card pad filters">
      <input v-model="q" class="input" type="search" placeholder="Search name, owner, phone, email" />
      <select v-model="state" class="input" aria-label="State">
        <option value="">Active and suspended</option><option value="active">Active</option><option value="suspended">Suspended</option>
      </select>
      <select v-model="sub" class="input" aria-label="Subscription">
        <option value="">Any subscription</option><option value="trial">On trial</option><option value="active">Paid</option>
        <option value="expired">Expired</option><option value="cancelled">Cancelled</option><option value="none">No plan</option>
      </select>
    </div>

    <div class="card">
      <p v-if="loading && !brands.length" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <p v-else-if="!brands.length" class="empty">No restaurants found.</p>
      <div v-else class="list">
        <router-link v-for="b in brands" :key="b.id" :to="'/brands/' + b.id" class="list-row rowlink">
          <div class="grow">
            <div class="title">{{ b.name }} <span v-if="!b.is_active" class="badge off">Suspended</span></div>
            <div class="small muted">{{ b.owner_name || '-' }}<span v-if="b.phone"> · {{ b.phone }}</span></div>
            <div class="small faint">{{ b.outlets }} outlet(s) · {{ b.users }} user(s) · since {{ fmtDate(b.created_at) }}</div>
          </div>
          <div class="right small">
            <div class="bold">{{ b.plan || 'No plan' }}</div>
            <span class="badge" :class="{ solid: b.sub_status === 'active', off: b.sub_status === 'expired' || b.sub_status === 'none' }">{{ b.sub_status === 'none' ? 'No plan' : label(b.sub_status) }}</span>
            <div v-if="b.sub_ends_at" class="muted">until {{ fmtDate(b.sub_ends_at) }}</div>
          </div>
        </router-link>
      </div>
    </div>
  </div>
</template>

<style scoped>
.filters { display: grid; grid-template-columns: 1fr 190px 190px; gap: 10px; }
.rowlink { text-decoration: none; }
@media (max-width: 640px) { .filters { grid-template-columns: 1fr; } }
</style>
