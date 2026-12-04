<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { useAuth } from '@/stores/auth'
import { fmtDate, fmtDateTime, label, daysText } from '@/lib/format'

const auth = useAuth()

const KIND = { lead: 'Lead', setup: 'Setup', trial: 'Trial', expired: 'Plan', invoice: 'Money', ticket: 'Support' }
const JOURNEY = [
  ['setting_up', 'Setting up', 'On trial, setup not finished'],
  ['trying', 'Using the trial', 'Set up, taking orders'],
  ['paying', 'Paying', 'Active plan'],
  ['expired', 'Expired', 'Plan ran out'],
  ['no_plan', 'No plan', 'Needs a plan'],
]
// the pipeline in three groups: who we are still talking to, who is a customer, who dropped out
const PIPELINE = [
  ['Selling', ['new', 'contacted', 'demo', 'demo_done']],
  ['Customers', ['trial', 'paid']],
  ['Dropped', ['trial_expired', 'not_renewed', 'lost']],
]
const QUIET = new Set(['trial_expired', 'not_renewed', 'lost'])

const d = ref(null)
const reminders = ref([])
const loading = ref(true)
const error = ref('')
const showAllAttention = ref(false)

async function load() {
  loading.value = true
  error.value = ''
  try {
    d.value = await api('/crm/dashboard')
    if (auth.can('leads.view')) reminders.value = await api('/crm/reminders').catch(() => [])
  } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const stages = computed(() => d.value?.leads_by_stage || {})
const leadTotal = computed(() => Object.values(stages.value).reduce((a, n) => a + n, 0))
const maxStage = computed(() => Math.max(1, ...Object.values(stages.value)))
const bar = (n) => (n ? Math.max(2, (n / maxStage.value) * 100) + '%' : '0')
const journeyTotal = computed(() => JOURNEY.reduce((a, j) => a + (d.value?.journey?.[j[0]] || 0), 0))
const share = (n) => (journeyTotal.value ? Math.max(n ? 2 : 0, (n / journeyTotal.value) * 100) + '%' : '0')

const attention = computed(() => d.value?.attention || [])
const attentionShown = computed(() => (showAllAttention.value ? attention.value : attention.value.slice(0, 5)))
const hasKpis = computed(() => d.value && (d.value.mrr !== undefined || d.value.brands || d.value.tickets || d.value.invoices))
const openTickets = computed(() => (d.value?.tickets ? d.value.tickets.open + d.value.tickets.in_progress : 0))
</script>

<template>
  <div class="page dash">
    <div class="page-head">
      <h1>Dashboard</h1>
      <button class="btn btn-outline btn-sm" :disabled="loading" @click="load">Refresh</button>
    </div>

    <p v-if="loading && !d" class="empty">Loading</p>
    <div v-else-if="error" class="card pad stack">
      <p class="error-text">{{ error }}</p>
      <div><button class="btn btn-outline" @click="load">Try again</button></div>
    </div>

    <template v-else-if="d">
      <!-- what needs a person right now -->
      <section v-if="d.attention" class="card">
        <header class="sh"><h2>Needs attention</h2><span class="count">{{ attention.length }}</span></header>
        <p v-if="!attention.length" class="empty">Nothing is waiting for you</p>
        <div v-else class="list">
          <router-link v-for="(a, i) in attentionShown" :key="i" :to="a.link" class="list-row rowlink">
            <span class="kind"><i class="dot" :class="{ hi: a.severity === 'high' }" />{{ KIND[a.kind] || a.kind }}</span>
            <div class="grow">
              <div class="title">{{ a.title }}</div>
              <div class="small muted">{{ a.detail }}</div>
            </div>
            <span class="small faint" aria-hidden="true">&rsaquo;</span>
          </router-link>
          <button v-if="attention.length > 5" class="more" @click="showAllAttention = !showAllAttention">
            {{ showAllAttention ? 'Show fewer' : `Show all ${attention.length}` }}
          </button>
        </div>
      </section>

      <!-- the four numbers -->
      <section v-if="hasKpis" class="card kpis">
        <div v-if="d.mrr !== undefined" class="kpi lead-kpi">
          <span class="k-label">Monthly revenue</span>
          <span class="k-num xl">{{ formatINR(d.mrr) }}</span>
          <span class="k-note">Active plans, before GST</span>
        </div>
        <router-link v-if="d.brands" to="/brands" class="kpi">
          <span class="k-label">Restaurants</span>
          <span class="k-num">{{ d.brands.total }}</span>
          <span class="k-note">{{ d.brands.active }} active, {{ d.outlets.live }} of {{ d.outlets.total }} outlets live</span>
        </router-link>
        <router-link v-if="d.tickets" to="/tickets" class="kpi">
          <span class="k-label">Open tickets</span>
          <span class="k-num">{{ openTickets }}</span>
          <span class="k-note">{{ d.tickets.in_progress }} in progress, {{ d.tickets.high_priority }} high priority</span>
        </router-link>
        <router-link v-if="d.invoices" to="/invoices" class="kpi">
          <span class="k-label">Unpaid invoices</span>
          <span class="k-num">{{ d.invoices.unpaid }}</span>
          <span class="k-note">{{ formatINR(d.invoices.amount_due) }} due</span>
        </router-link>
      </section>

      <div class="cols">
        <div class="col">
          <!-- the pipeline: the one chart on this page -->
          <section v-if="d.leads_by_stage" class="card pipe">
            <header class="sh">
              <h2>Sales pipeline</h2>
              <span class="spacer" />
              <router-link class="small link" to="/leads">{{ leadTotal }} leads</router-link>
            </header>
            <div v-for="g in PIPELINE" :key="g[0]" class="grp">
              <div class="grp-name">{{ g[0] }}</div>
              <div v-for="s in g[1]" :key="s" class="bar-row">
                <span class="bar-label">{{ label(s) }}</span>
                <div class="bar"><span :class="{ quiet: QUIET.has(s) }" :style="{ width: bar(stages[s] || 0) }" /></div>
                <span class="bar-n">{{ stages[s] || 0 }}</span>
              </div>
            </div>
          </section>

          <section v-if="d.journey" class="card">
            <header class="sh"><h2>Customer journey</h2><span class="count">{{ journeyTotal }}</span></header>
            <div class="journey">
              <div v-for="j in JOURNEY" :key="j[0]" class="step">
                <span class="k-num">{{ d.journey[j[0]] || 0 }}</span>
                <span class="step-name">{{ j[1] }}</span>
                <span class="k-note">{{ j[2] }}</span>
                <span class="mini"><span :style="{ width: share(d.journey[j[0]] || 0) }" /></span>
              </div>
            </div>
          </section>

        </div>

        <div class="col">
          <section v-if="auth.can('leads.view')" class="card">
            <header class="sh"><h2>Follow-ups today</h2><span class="count">{{ reminders.length }}</span></header>
            <p v-if="!reminders.length" class="empty">No follow-ups due</p>
            <div v-else class="list">
              <router-link v-for="r in reminders.slice(0, 6)" :key="r.id" to="/leads" class="list-row rowlink">
                <div class="grow">
                  <div class="title">{{ r.business_name }}</div>
                  <div class="small muted">{{ r.contact_name }}, {{ r.phone }}</div>
                </div>
                <div class="right small nowrap">
                  <div v-if="r.overdue" class="bold">Overdue</div>
                  <div class="muted">{{ fmtDateTime(r.remind_at) }}</div>
                </div>
              </router-link>
            </div>
          </section>

          <section v-if="d.expiring_soon" class="card">
            <header class="sh"><h2>Expiring in 14 days</h2><span class="count">{{ d.expiring_soon.length }}</span></header>
            <p v-if="!d.expiring_soon.length" class="empty">Nothing is about to expire</p>
            <div v-else class="list">
              <router-link v-for="e in d.expiring_soon" :key="e.brand_id" :to="'/brands/' + e.brand_id" class="list-row rowlink">
                <div class="grow">
                  <div class="title">{{ e.brand }}</div>
                  <div class="small muted">{{ e.plan }}, {{ label(e.status) }}</div>
                </div>
                <div class="right small nowrap"><div class="bold">{{ fmtDate(e.ends_at) }}</div><div class="muted">{{ daysText(e.days_left) }}</div></div>
              </router-link>
            </div>
          </section>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.dash { max-width: 1280px; gap: 16px; }
.dash h2 { font-size: 14px; font-weight: 600; }
.nowrap { white-space: nowrap; }
.rowlink { text-decoration: none; transition: background-color .12s ease-out; }
.link { text-decoration: none; color: var(--c-text-muted); }
.link:hover { color: var(--c-text); }

/* section header: a name and a quiet count */
.sh { display: flex; align-items: center; gap: 8px; padding: 12px 16px; border-bottom: 1px solid var(--c-border); }
.count { font-size: 12px; font-variant-numeric: tabular-nums; color: var(--c-text-muted); }

/* attention rows: a quiet kind label in a fixed column, a filled dot for the urgent ones */
.kind { display: inline-flex; align-items: center; gap: 8px; width: 80px; flex-shrink: 0; font-size: 12px; color: var(--c-text-muted); }
.dot { width: 8px; height: 8px; border-radius: 50%; border: 1px solid var(--c-border-strong); flex-shrink: 0; }
.dot.hi { background: var(--c-primary); border-color: var(--c-primary); }
.more { width: 100%; padding: 12px 16px; background: transparent; border: 0; border-top: 1px solid var(--c-border); color: var(--c-text-muted); cursor: pointer; border-radius: 0 0 14px 14px; transition: background-color .12s ease-out; }
.more:hover { background: var(--c-surface-alt); color: var(--c-text); }

/* the four numbers, one card with hairline dividers */
.kpis { display: grid; grid-template-columns: 1.4fr 1fr 1fr 1fr; }
.kpi { display: flex; flex-direction: column; gap: 4px; padding: 20px; text-decoration: none; border-left: 1px solid var(--c-border); transition: background-color .12s ease-out; }
.kpi:first-child { border-left: 0; border-radius: 14px 0 0 14px; }
.kpi:last-child { border-radius: 0 14px 14px 0; }
a.kpi:hover { background: var(--c-surface-alt); }
.k-label { font-size: 13px; color: var(--c-text-muted); }
.k-num { font-size: 28px; line-height: 32px; font-weight: 600; font-variant-numeric: tabular-nums; }
.k-num.xl { font-size: 36px; line-height: 40px; }
.k-note { font-size: 12px; color: var(--c-text-faint); }

.cols { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.col { display: flex; flex-direction: column; gap: 16px; min-width: 0; }

/* pipeline */
.pipe { padding-bottom: 8px; }
.grp { padding: 12px 16px 4px; }
.grp + .grp { border-top: 1px solid var(--c-border); }
.grp-name { font-size: 12px; color: var(--c-text-muted); margin-bottom: 8px; }
.bar-row { display: grid; grid-template-columns: 112px minmax(0, 1fr) 40px; align-items: center; gap: 12px; height: 28px; }
.bar-label { font-size: 13px; }
.bar { height: 8px; border-radius: 4px; background: var(--c-surface-alt); border: 1px solid var(--c-border); overflow: hidden; }
.bar span { display: block; height: 100%; background: var(--c-primary); }
.bar span.quiet { background: var(--c-border-strong); }
.bar-n { text-align: right; font-weight: 600; font-variant-numeric: tabular-nums; }

/* journey */
.journey { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); }
.step { display: flex; flex-direction: column; gap: 4px; padding: 16px; border-left: 1px solid var(--c-border); }
.step:first-child { border-left: 0; }
.step-name { font-size: 13px; }
.mini { height: 4px; border-radius: 2px; background: var(--c-surface-alt); border: 1px solid var(--c-border); margin-top: 8px; overflow: hidden; }
.mini span { display: block; height: 100%; background: var(--c-primary); }

@media (max-width: 960px) {
  .kpis { grid-template-columns: 1fr 1fr; }
  .kpi { border-left: 0; border-top: 1px solid var(--c-border); border-radius: 0 !important; }
  .kpi:nth-child(-n + 2) { border-top: 0; }
  .kpi:nth-child(even) { border-left: 1px solid var(--c-border); }
  .cols { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 640px) {
  .journey { grid-template-columns: 1fr 1fr; }
  .step { border-left: 0; border-top: 1px solid var(--c-border); }
  .step:nth-child(-n + 2) { border-top: 0; }
  .step:nth-child(even) { border-left: 1px solid var(--c-border); }
  .kpi { padding: 16px; }
  .k-num.xl { font-size: 28px; line-height: 32px; }
  .bar-row { grid-template-columns: 96px minmax(0, 1fr) 32px; }
}
</style>
