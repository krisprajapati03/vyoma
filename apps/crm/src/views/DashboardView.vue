<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { fmtDate, fmtDateTime, label, STAGES, daysText } from '@/lib/format'

const KIND = { lead: 'Lead', setup: 'Setup', trial: 'Trial', expired: 'Plan', invoice: 'Money', ticket: 'Support' }
const JOURNEY = [
  ['setting_up', 'Setting up', 'On trial, setup not finished'],
  ['trying', 'Using the trial', 'Set up, taking orders'],
  ['paying', 'Paying', 'Active plan'],
  ['expired', 'Expired', 'Plan ran out'],
  ['no_plan', 'No plan', 'Needs a plan'],
]

const d = ref(null)
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try { d.value = await api('/crm/dashboard') } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const maxStage = computed(() => Math.max(1, ...STAGES.map((s) => d.value?.leads_by_stage?.[s] || 0)))
const leadTotal = computed(() => STAGES.reduce((a, s) => a + (d.value?.leads_by_stage?.[s] || 0), 0))
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Dashboard</h1>
      <button class="btn btn-outline btn-sm" :disabled="loading" @click="load">Refresh</button>
    </div>

    <p v-if="loading && !d" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack">
      <p class="error-text">{{ error }}</p>
      <div><button class="btn btn-outline" @click="load">Try again</button></div>
    </div>

    <template v-else-if="d">
      <!-- 1. what needs a human RIGHT NOW -->
      <div v-if="d.attention" class="card">
        <div class="list-head">Needs attention ({{ d.attention.length }})</div>
        <p v-if="!d.attention.length" class="empty">All clear. Nothing is waiting for you.</p>
        <div v-else class="list">
          <router-link v-for="(a, i) in d.attention" :key="i" :to="a.link" class="list-row rowlink">
            <span class="badge" :class="{ solid: a.severity === 'high' }">{{ KIND[a.kind] || a.kind }}</span>
            <div class="grow">
              <div class="title">{{ a.title }}</div>
              <div class="small muted">{{ a.detail }}</div>
            </div>
            <span class="small faint">›</span>
          </router-link>
        </div>
      </div>

      <!-- 2. where every customer is on the journey -->
      <div v-if="d.journey" class="card pad stack">
        <h3>Customer journey</h3>
        <div class="subs">
          <div v-for="j in JOURNEY" :key="j[0]" class="sub">
            <strong class="mid">{{ d.journey[j[0]] || 0 }}</strong>
            <span class="muted small">{{ j[1] }}</span>
            <span class="faint small">{{ j[2] }}</span>
          </div>
        </div>
      </div>

      <div class="stats">
        <div v-if="d.mrr !== undefined" class="card pad stat">
          <span class="muted small">Monthly recurring revenue</span>
          <strong class="big">{{ formatINR(d.mrr) }}</strong>
          <span class="faint small">Active plans, before GST</span>
        </div>
        <router-link v-if="d.brands" to="/brands" class="card pad stat link">
          <span class="muted small">Restaurants</span>
          <strong class="big">{{ d.brands.total }}</strong>
          <span class="faint small">{{ d.brands.active }} active · {{ d.outlets.total }} outlets ({{ d.outlets.live }} live)</span>
        </router-link>
        <router-link v-if="d.tickets" to="/tickets" class="card pad stat link">
          <span class="muted small">Open tickets</span>
          <strong class="big">{{ d.tickets.open + d.tickets.in_progress }}</strong>
          <span class="faint small">{{ d.tickets.in_progress }} in progress · {{ d.tickets.high_priority }} high priority</span>
        </router-link>
        <router-link v-if="d.invoices" to="/invoices" class="card pad stat link">
          <span class="muted small">Unpaid invoices</span>
          <strong class="big">{{ d.invoices.unpaid }}</strong>
          <span class="faint small">{{ formatINR(d.invoices.amount_due) }} due</span>
        </router-link>
      </div>

      <div class="two">
        <div v-if="d.subscriptions" class="card pad stack">
          <h3>Subscriptions</h3>
          <div class="subs">
            <div v-for="k in ['trial', 'active', 'expired', 'cancelled', 'none']" :key="k" class="sub">
              <strong class="mid">{{ d.subscriptions[k] || 0 }}</strong>
              <span class="muted small">{{ k === 'none' ? 'No plan' : label(k) }}</span>
            </div>
          </div>
        </div>

        <div v-if="d.leads_by_stage" class="card pad stack">
          <div class="row"><h3>Leads by stage</h3><span class="spacer" /><router-link class="small" to="/leads">{{ leadTotal }} total</router-link></div>
          <div v-for="s in STAGES" :key="s" class="bar-row">
            <span class="bar-label">{{ label(s) }}</span>
            <div class="bar"><span :style="{ width: ((d.leads_by_stage[s] || 0) / maxStage) * 100 + '%' }" /></div>
            <strong class="bar-n">{{ d.leads_by_stage[s] || 0 }}</strong>
          </div>
        </div>
      </div>

      <div v-if="d.activity" class="card">
        <div class="list-head">Recent activity</div>
        <p v-if="!d.activity.length" class="empty">Nothing has happened yet.</p>
        <div v-else class="list">
          <component :is="a.link ? 'router-link' : 'div'" v-for="(a, i) in d.activity" :key="i" :to="a.link || undefined" class="list-row rowlink">
            <div class="grow">
              <div class="title"><b>{{ a.actor }}</b> {{ a.text }}</div>
            </div>
            <span class="small muted">{{ fmtDateTime(a.at) }}</span>
          </component>
        </div>
      </div>

      <div v-if="d.expiring_soon" class="card">
        <div class="list-head">Expiring in the next 14 days ({{ d.expiring_soon.length }})</div>
        <p v-if="!d.expiring_soon.length" class="empty">Nothing is about to expire.</p>
        <div v-else class="list">
          <router-link v-for="e in d.expiring_soon" :key="e.brand_id" :to="'/brands/' + e.brand_id" class="list-row rowlink">
            <div class="grow">
              <div class="title">{{ e.brand }}</div>
              <div class="small muted">{{ e.plan }} · {{ label(e.status) }}</div>
            </div>
            <div class="right small"><div class="bold">{{ fmtDate(e.ends_at) }}</div><div class="muted">{{ daysText(e.days_left) }}</div></div>
          </router-link>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 12px; }
.stat { display: flex; flex-direction: column; gap: 4px; text-decoration: none; }
.stat.link:hover { background: var(--c-surface-alt); }
.big { font-size: 26px; line-height: 1.1; }
.mid { font-size: 22px; }
.two { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 12px; }
.subs { display: grid; grid-template-columns: repeat(auto-fit, minmax(80px, 1fr)); gap: 12px; }
.sub { display: flex; flex-direction: column; }
.bar-row { display: flex; align-items: center; gap: 10px; }
.bar-label { width: 52px; font-size: 13px; }
.bar { flex: 1; height: 12px; border-radius: 6px; background: var(--c-secondary); overflow: hidden; }
.bar span { display: block; height: 100%; background: var(--c-primary); border-radius: 6px; min-width: 0; }
.bar-n { width: 28px; text-align: right; }
.rowlink { text-decoration: none; }
</style>
