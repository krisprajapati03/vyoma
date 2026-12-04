<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import { label } from '@/lib/format'

const auth = useAuth()
const toast = useToast()
const seeAll = computed(() => auth.can('reports.all'))

const iso = (d) => d.toLocaleDateString('en-CA', { timeZone: 'Asia/Kolkata' })
const today = new Date()
const from = ref(iso(new Date(today.getTime() - 29 * 86400000)))
const to = ref(iso(today))
const tab = ref('agents')
const loading = ref(false)

const agents = ref([])
const sources = ref([])
const attempts = ref({ buckets: [], leads: [] })
const bucket = ref(null)

async function load() {
  loading.value = true
  try {
    const range = `from=${from.value}&to=${to.value}`
    if (tab.value === 'agents') agents.value = (await api('/crm/reports/agents?' + range)).agents
    else if (tab.value === 'sources') sources.value = (await api('/crm/reports/sources?' + range)).sources
    else attempts.value = await api('/crm/reports/call-attempts' + (bucket.value == null ? '' : '?bucket=' + bucket.value))
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)
watch([tab, from, to], () => { bucket.value = null; load() })
function pick(n) { bucket.value = bucket.value === n ? null : n; load() }
const attemptLabel = (n) => (n === 5 ? '5 or more calls' : n === 0 ? 'Never called' : n + (n === 1 ? ' call' : ' calls'))
const pct = (a, b) => (b ? Math.round((a / b) * 100) + '%' : '-')
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Sales reports</h1></div>

    <div class="card pad stack">
      <div class="row wrap">
        <button class="btn btn-sm" :class="tab === 'agents' ? '' : 'btn-outline'" @click="tab = 'agents'">{{ seeAll ? 'Sales team' : 'My numbers' }}</button>
        <button class="btn btn-sm" :class="tab === 'sources' ? '' : 'btn-outline'" @click="tab = 'sources'">Lead sources</button>
        <button class="btn btn-sm" :class="tab === 'attempts' ? '' : 'btn-outline'" @click="tab = 'attempts'">Call attempts</button>
        <span class="spacer" />
        <template v-if="tab !== 'attempts'">
          <input v-model="from" class="input dt" type="date" aria-label="From" />
          <span class="muted">to</span>
          <input v-model="to" class="input dt" type="date" aria-label="To" />
        </template>
      </div>
      <p v-if="tab === 'agents'" class="small faint">Calls, talk time and follow-ups are what was logged on leads in this period. Trials and paid count restaurants onboarded in this period from the person's leads.</p>
      <p v-if="tab === 'sources'" class="small faint">Leads created in this period, grouped by where they came from, and how far they got.</p>
      <p v-if="tab === 'attempts'" class="small faint">Open leads (not yet on trial) by how many times they were called. {{ seeAll ? '' : 'Only your own leads.' }}</p>
    </div>

    <div class="card pad">
      <p v-if="loading" class="empty">Loading</p>

      <div v-else-if="tab === 'agents'" class="scroll">
        <p v-if="!agents.length" class="empty">No data</p>
        <table v-else class="rep">
          <thead><tr><th>Name</th><th>Leads owned</th><th>Received</th><th>Calls</th><th>Connected</th><th>Talk (min)</th><th>Follow-ups</th><th>Demos booked</th><th>Trials</th><th>Paid</th></tr></thead>
          <tbody>
            <tr v-for="a in agents" :key="a.user_id">
              <td>{{ a.name }}</td><td>{{ a.owned_leads }}</td><td>{{ a.leads_received }}</td><td>{{ a.calls }}</td>
              <td>{{ a.connected_calls }} <span class="faint">({{ pct(a.connected_calls, a.calls) }})</span></td>
              <td>{{ a.talk_minutes }}</td><td>{{ a.follow_ups }}</td><td>{{ a.demos_booked }}</td><td>{{ a.trials_started }}</td><td>{{ a.paid }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="tab === 'sources'" class="scroll">
        <p v-if="!sources.length" class="empty">No leads in this period</p>
        <table v-else class="rep">
          <thead><tr><th>Source</th><th>Leads</th><th>Hot</th><th>Called</th><th>Demo</th><th>Trial</th><th>Paid</th><th>Lost</th><th>Lead to paid</th></tr></thead>
          <tbody>
            <tr v-for="s in sources" :key="s.source">
              <td>{{ label(s.source) }}</td><td>{{ s.leads }}</td><td>{{ s.hot }}</td><td>{{ s.contacted }}</td><td>{{ s.demos }}</td>
              <td>{{ s.trials }}</td><td>{{ s.paid }}</td><td>{{ s.lost }}</td><td>{{ pct(s.paid, s.leads) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else class="stack">
        <div class="row wrap">
          <button v-for="b in attempts.buckets" :key="b.attempts" class="btn" :class="bucket === b.attempts ? '' : 'btn-outline'" @click="pick(b.attempts)">
            {{ attemptLabel(b.attempts) }}: {{ b.leads }}
          </button>
        </div>
        <p v-if="bucket == null" class="muted">Tap a number to see those leads.</p>
        <p v-else-if="!attempts.leads.length" class="empty">No leads here</p>
        <div v-else class="list">
          <div v-for="l in attempts.leads" :key="l.id" class="list-row">
            <div class="grow">
              <div class="title">{{ l.business_name }}</div>
              <div class="small muted">{{ l.contact_name }} · {{ l.phone }} · Owner: {{ l.owner || 'unassigned' }}</div>
            </div>
            <span class="badge">{{ label(l.stage) }}</span>
            <router-link to="/leads" class="btn btn-outline btn-sm">Leads</router-link>
          </div>
        </div>
        <p v-if="bucket != null && attempts.leads.length === 200" class="small faint">Showing the newest 200.</p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dt { width: 150px; }
.scroll { overflow-x: auto; }
.rep { width: 100%; border-collapse: collapse; }
.rep th, .rep td { padding: 8px 10px; text-align: right; border-bottom: 1px solid var(--c-border); white-space: nowrap; }
.rep th:first-child, .rep td:first-child { text-align: left; }
.rep th { font-weight: 600; color: var(--c-text-muted); }
</style>
