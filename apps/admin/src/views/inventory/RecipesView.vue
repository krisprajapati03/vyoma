<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { formatINR } from '@shared/api/money'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'

const toast = useToast()
const items = ref([])
const materials = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const search = ref('')
const edit = ref(null) // { item_id, name, price, lines: [{material_id, quantity}] }

async function load() {
  loading.value = true
  error.value = ''
  try { ;[items.value, materials.value] = await Promise.all([api('/stock/recipes'), api('/stock/materials')]) }
  catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const shown = computed(() => {
  const q = search.value.trim().toLowerCase()
  return q ? items.value.filter((i) => i.name.toLowerCase().includes(q) || i.category.toLowerCase().includes(q)) : items.value
})

async function open(it) {
  try {
    const r = await api(`/stock/recipes/${it.item_id}`)
    edit.value = { item_id: it.item_id, name: r.name, price: r.price, lines: r.lines.map((l) => ({ material_id: l.material_id, quantity: String(l.quantity) })) }
    if (!edit.value.lines.length) edit.value.lines.push({ material_id: '', quantity: '' })
  } catch (e) { toast.error(e.message) }
}
const mat = (id) => materials.value.find((m) => m.id === id)
const cost = computed(() => (edit.value ? Math.round(edit.value.lines.reduce((s, l) => s + (Number(l.quantity) || 0) * (mat(l.material_id)?.cost_per_unit || 0), 0)) : 0))
const pct = computed(() => (edit.value && edit.value.price > 0 ? Math.round((cost.value * 1000) / edit.value.price) / 10 : 0))

async function save() {
  const f = edit.value
  const lines = f.lines.filter((l) => l.material_id).map((l) => ({ material_id: l.material_id, quantity: Number(l.quantity) }))
  busy.value = true
  try { await api(`/stock/recipes/${f.item_id}`, { method: 'PUT', body: { lines } }); toast.ok('Recipe saved'); edit.value = null; await load() }
  catch (e) { toast.error(e.message) } finally { busy.value = false }
}
const clear = () => { edit.value.lines = [{ material_id: '', quantity: '' }] }
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Recipes</h1></div>
    <p class="muted small">Say how much of each material goes into ONE portion. Stock is deducted automatically when a bill is paid. Dishes without a recipe are skipped.</p>
    <input class="input search" v-model="search" placeholder="Search dishes..." />

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><p class="error-text">{{ error }}</p><button class="btn btn-outline" @click="load">Try again</button></div>
    <div v-else-if="!shown.length" class="card empty">{{ search ? 'No dishes match.' : 'No menu items yet. Add items in the Items page first.' }}</div>
    <div v-else class="card">
      <div v-for="i in shown" :key="i.item_id" class="list-row">
        <div class="grow">
          <div class="title">{{ i.name }}</div>
          <div class="small muted">{{ i.category }} · price {{ formatINR(i.price) }}
            <template v-if="i.line_count"> · cost {{ formatINR(i.cost) }} ({{ Math.round(i.food_cost_pct * 10) / 10 }}%)</template></div>
        </div>
        <span class="badge" :class="{ off: !i.line_count }">{{ i.line_count ? i.line_count + ' material' + (i.line_count === 1 ? '' : 's') : 'No recipe' }}</span>
        <button class="btn btn-outline btn-sm" @click="open(i)">{{ i.line_count ? 'Edit' : 'Add' }}</button>
      </div>
    </div>

    <Modal v-if="edit" :title="`Recipe: ${edit.name}`" @close="edit = null">
      <form class="stack" id="recform" @submit.prevent="save">
        <div v-for="(l, i) in edit.lines" :key="i" class="line">
          <select class="input" v-model="l.material_id">
            <option value="">Choose material</option>
            <option v-for="m in materials" :key="m.id" :value="m.id">{{ m.name }} ({{ m.unit }})</option>
          </select>
          <input class="input q" type="number" min="0.001" step="0.001" inputmode="decimal" v-model="l.quantity" :required="!!l.material_id" :placeholder="'Qty' + (mat(l.material_id) ? ' (' + mat(l.material_id).unit + ')' : '')" />
          <button type="button" class="btn btn-ghost btn-sm" aria-label="Remove" :disabled="edit.lines.length === 1 && !l.material_id" @click="edit.lines.length === 1 ? clear() : edit.lines.splice(i, 1)">✕</button>
        </div>
        <div><button type="button" class="btn btn-outline btn-sm" @click="edit.lines.push({ material_id: '', quantity: '' })">+ Add material</button></div>
        <div class="card pad">
          <div class="row"><span>Selling price</span><span class="spacer" /><span class="bold">{{ formatINR(edit.price) }}</span></div>
          <div class="row"><span>Food cost per portion</span><span class="spacer" /><span class="bold">{{ formatINR(cost) }}</span></div>
          <div class="row"><span>Food cost</span><span class="spacer" /><span class="bold">{{ pct }}% of price</span></div>
        </div>
        <p class="hint">Leave all lines empty and save to remove the recipe.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="edit = null">Cancel</button><button class="btn" form="recform" :disabled="busy">Save recipe</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.search { max-width: 360px; }
.line { display: grid; grid-template-columns: 1fr 110px auto; gap: 8px; align-items: center; }
@media (max-width: 480px) { .line { grid-template-columns: 1fr 90px auto; } }
</style>
