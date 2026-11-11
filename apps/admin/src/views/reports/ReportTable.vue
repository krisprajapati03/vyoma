<script setup>
// Responsive table: a real table on desktop (scrolls inside its own box if wide), stacked cards on phones.
const props = defineProps({
  columns: { type: Array, required: true }, // { key, label, align?: 'right', fmt?: (value,row)=>string, strong?: bool }
  rows: { type: Array, default: () => [] },
  total: { type: Object, default: null },
  limit: { type: Number, default: 0 }, // show only the first N rows (0 = all)
})
const shown = () => (props.limit && props.rows.length > props.limit ? props.rows.slice(0, props.limit) : props.rows)
const cell = (c, r) => { const v = r[c.key]; return c.fmt ? c.fmt(v, r) : (v ?? '') }
</script>

<template>
  <div class="card tbox">
    <table class="rt">
      <thead><tr><th v-for="c in columns" :key="c.key" :class="{ right: c.align === 'right' }">{{ c.label }}</th></tr></thead>
      <tbody>
        <tr v-for="(r, i) in shown()" :key="i">
          <td v-for="c in columns" :key="c.key" :data-label="c.label" :class="{ right: c.align === 'right', bold: c.strong }">{{ cell(c, r) }}</td>
        </tr>
        <tr v-if="!rows.length"><td class="none" :colspan="columns.length">Nothing to show.</td></tr>
      </tbody>
      <tfoot v-if="total">
        <tr><td v-for="c in columns" :key="c.key" :data-label="c.label" :class="{ right: c.align === 'right' }">{{ cell(c, total) }}</td></tr>
      </tfoot>
    </table>
    <p v-if="limit && rows.length > limit" class="more small muted">Showing the first {{ limit }} of {{ rows.length }}. Download the CSV for the full list.</p>
  </div>
</template>

<style scoped>
.tbox { overflow-x: auto; max-width: 100%; }
.rt { width: 100%; border-collapse: collapse; font-size: 14px; }
.rt th { text-align: left; font-size: 12px; font-weight: 700; color: var(--c-text-muted); padding: 10px 12px; background: var(--c-surface-alt); border-bottom: 1px solid var(--c-border); white-space: nowrap; }
.rt td { padding: 10px 12px; border-bottom: 1px solid var(--c-border); font-variant-numeric: tabular-nums; }
.rt th.right, .rt td.right { text-align: right; }
.rt tbody tr:hover { background: var(--c-surface-alt); }
.rt td.none { text-align: center; color: var(--c-text-muted); }
.rt tfoot td { font-weight: 800; border-top: 2px solid var(--c-border-strong); border-bottom: 0; background: var(--c-surface-alt); }
.more { padding: 10px 12px; }
@media (max-width: 640px) {
  .rt, .rt tbody, .rt tfoot, .rt tr, .rt td { display: block; }
  .rt thead { display: none; }
  .rt tr { padding: 8px 12px; border-bottom: 1px solid var(--c-border); }
  .rt td { display: flex; justify-content: space-between; gap: 12px; padding: 4px 0; border: 0; text-align: right !important; }
  .rt td[data-label]::before { content: attr(data-label); color: var(--c-text-muted); font-weight: 600; font-size: 12px; text-align: left; flex-shrink: 0; }
  .rt td.none { display: block; text-align: center !important; }
  .rt td:first-child { font-weight: 700; }
  .rt tfoot tr { background: var(--c-surface-alt); border-top: 2px solid var(--c-border-strong); border-bottom: 0; }
  .rt tfoot td { border: 0; }
}
</style>
