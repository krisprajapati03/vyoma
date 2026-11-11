<script setup>
// Item-wise sales: what sold, how much (pieces, or kilograms for sweets sold by weight), and how much money.
// Search, pick a category, and tap an item to see it day by day.
import { ref, computed, watch } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatWeight } from '@shared/api/weight'
import Modal from '@shared/ui/Modal.vue'
import ReportPanel from './ReportPanel.vue'
import ReportTable from './ReportTable.vue'
import StatTiles from './StatTiles.vue'
import BarChart from './BarChart.vue'
import { money, num, pct, fmtDayLong, fmtRange, downloadCsv } from './reportUtil'

const props = defineProps({ from: String, to: String })
const toast = useToast()

const search = ref('')
const cat = ref('all')
const sort = ref('amount')
const item = ref(null)        // the item whose days are open
const daily = ref(null)
const dailyLoading = ref(false)
const downloading = ref(false)

watch(() => [props.from, props.to], () => { item.value = null })

// pieces for normal items, kilograms for items sold by weight
const sold = (x) => (x.sold_by === 'weight' ? formatWeight(x.weight_g) : num(x.qty))
const soldTotal = (x) => (x.sold_by === 'weight' ? formatWeight(x.weight_g) : num(x.qty))

const sorters = {
  amount: (a, b) => b.amount - a.amount,
  name: (a, b) => a.item.localeCompare(b.item),
  bills: (a, b) => b.bills - a.bills || b.amount - a.amount,
}
const list = (d) => d.items
  .filter((x) => (cat.value === 'all' || x.category === cat.value) && (!search.value.trim() || x.item.toLowerCase().includes(search.value.trim().toLowerCase())))
  .sort(sorters[sort.value])

const tiles = (d) => {
  const t = [{ label: 'Pieces sold', value: num(d.totals.qty), sub: 'Items sold one by one' }]
  if (d.totals.weight_g) t.push({ label: 'Sold by weight', value: formatWeight(d.totals.weight_g), sub: 'Peda, sweets and similar' })
  t.push({ label: 'Item sales', value: money(d.totals.amount), sub: 'Before bill discount and tax' })
  if (d.totals.void_qty) t.push({ label: 'Removed items', value: num(d.totals.void_qty), sub: money(d.totals.void_amount) + ' not counted above' })
  return t
}
const top = (d) => d.items.slice(0, 10).map((x) => ({ label: x.item.slice(0, 8), value: x.amount, title: `${x.item}: ${money(x.amount)} (${soldTotal(x)})` }))
const catCols = [
  { key: 'category', label: 'Category', strong: true },
  { key: 'qty', label: 'Pieces', align: 'right', fmt: (v) => (v ? num(v) : '-') },
  { key: 'weight_g', label: 'Weight', align: 'right', fmt: (v) => (v ? formatWeight(v) : '-') },
  { key: 'amount', label: 'Amount', align: 'right', fmt: money },
  { key: 'share_pct', label: 'Share', align: 'right', fmt: pct },
]

async function openItem(x) {
  item.value = x
  daily.value = null
  dailyLoading.value = true
  try {
    daily.value = await api('/reports/items/daily?' + new URLSearchParams({ from: props.from, to: props.to, item_id: x.item_id }))
  } catch (e) { toast.error(e.message); item.value = null } finally { dailyLoading.value = false }
}
async function csv() {
  downloading.value = true
  try { await downloadCsv('/reports/items/daily', { from: props.from, to: props.to, item_id: item.value.item_id }) } catch (e) { toast.error(e.message) } finally { downloading.value = false }
}
</script>

<template>
  <ReportPanel path="/reports/items" :from="from" :to="to" :is-empty="(d) => d.items.length === 0">
    <template #default="{ data }">
      <StatTiles :tiles="tiles(data)" />
      <div class="card pad"><h3 class="ch">Top 10 items by amount</h3><BarChart :items="top(data)" :format="money" /></div>

      <h3>Categories</h3>
      <ReportTable :columns="catCols" :rows="data.categories" />

      <h3>Items</h3>
      <div class="card pad filters">
        <input class="input" v-model="search" placeholder="Search an item..." />
        <select class="input" v-model="cat">
          <option value="all">All categories</option>
          <option v-for="c in data.categories" :key="c.category" :value="c.category">{{ c.category }}</option>
        </select>
        <select class="input" v-model="sort">
          <option value="amount">Most money first</option>
          <option value="bills">Most bills first</option>
          <option value="name">A to Z</option>
        </select>
      </div>

      <div class="card">
        <div class="list-head small row"><span class="grow">Item <span class="muted">(tap one to see it day by day)</span></span><span class="soldh">Sold</span><span class="amth">Amount</span></div>
        <p v-if="!list(data).length" class="empty">No item matches.</p>
        <div v-else class="list">
          <button v-for="x in list(data)" :key="x.item_id" class="list-row rowbtn" @click="openItem(x)">
            <div class="grow">
              <div class="title">{{ x.item }}</div>
              <div class="small muted">{{ x.category }} · {{ num(x.bills) }} bill{{ x.bills === 1 ? '' : 's' }}<span v-if="x.void_qty"> · {{ num(x.void_qty) }} removed ({{ money(x.void_amount) }})</span></div>
            </div>
            <div class="sold bold">{{ sold(x) }}</div>
            <div class="amt"><div class="bold">{{ money(x.amount) }}</div><div class="small muted">{{ pct(x.share_pct) }}</div></div>
          </button>
        </div>
      </div>
    </template>
  </ReportPanel>

  <Modal v-if="item" :title="item.item" wide @close="item = null">
    <p v-if="dailyLoading" class="empty">Loading...</p>
    <div v-else-if="daily" class="stack">
      <p class="muted small">Day by day: {{ fmtRange(from, to) }}</p>
      <p v-if="!daily.days.length" class="empty">Not sold in this period.</p>
      <div v-else class="list card">
        <div class="list-row dh small bold"><span class="grow">Day</span><span class="c">Sold</span><span class="c">Bills</span><span class="c">Amount</span></div>
        <div v-for="d in daily.days" :key="d.date" class="list-row">
          <span class="grow title">{{ fmtDayLong(d.date) }}</span>
          <span class="c">{{ daily.sold_by === 'weight' ? formatWeight(d.weight_g) : num(d.qty) }}</span>
          <span class="c">{{ num(d.bills) }}</span>
          <span class="c bold">{{ money(d.amount) }}</span>
        </div>
        <div class="list-row dh bold">
          <span class="grow">Total</span>
          <span class="c">{{ daily.sold_by === 'weight' ? formatWeight(daily.totals.weight_g) : num(daily.totals.qty) }}</span>
          <span class="c">{{ num(daily.totals.bills) }}</span>
          <span class="c">{{ money(daily.totals.amount) }}</span>
        </div>
      </div>
    </div>
    <template #footer>
      <button class="btn btn-outline" :disabled="downloading || !daily" @click="csv">{{ downloading ? 'Preparing...' : 'Download CSV' }}</button>
      <button class="btn" @click="item = null">Close</button>
    </template>
  </Modal>
</template>

<style scoped>
.ch { margin-bottom: 8px; }
.filters { display: grid; grid-template-columns: 2fr 1.4fr 1.2fr; gap: 10px; }
.rowbtn { width: 100%; background: transparent; border: 0; border-bottom: 1px solid var(--c-border); text-align: left; cursor: pointer; }
.soldh, .sold { min-width: 90px; text-align: right; font-variant-numeric: tabular-nums; }
.amth { min-width: 110px; text-align: right; }
.amt { min-width: 110px; text-align: right; font-variant-numeric: tabular-nums; }
.list-head { display: flex; align-items: center; gap: 12px; }
.list-head .grow { flex: 1; min-width: 0; }
.title { white-space: normal; }
.c { min-width: 84px; text-align: right; font-variant-numeric: tabular-nums; }
.dh { background: var(--c-surface-alt); }
@media (max-width: 640px) {
  .filters { grid-template-columns: 1fr; }
  .soldh, .sold { min-width: 64px; }
  .amth, .amt { min-width: 92px; }
  .c { min-width: 58px; }
}
</style>
