<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'

const toast = useToast()
const items = ref([])
const cats = ref([])
const loading = ref(true)
const catFilter = ref('all')
const search = ref('')
const form = ref(null)
const removing = ref(null)
const busy = ref(false)

async function load() {
  loading.value = true
  try {
    ;[items.value, cats.value] = await Promise.all([api('/items'), api('/categories')])
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

const shown = computed(() => {
  const q = search.value.trim().toLowerCase()
  return items.value.filter((i) =>
    (catFilter.value === 'all' || i.category_id === catFilter.value) && (!q || i.name.toLowerCase().includes(q)))
})

const foodTypes = [
  { v: 'veg', t: 'Veg' }, { v: 'non_veg', t: 'Non-veg' }, { v: 'egg', t: 'Egg' }, { v: 'none', t: 'Other' },
]

function openNew() {
  form.value = {
    name: '', category_id: catFilter.value !== 'all' ? catFilter.value : (cats.value[0]?.id || ''), price: '',
    food_type: 'veg', sold_by: 'unit', outside_gst: false, description: '', sort_order: 0, outlet_price: '', available: true,
  }
}
function openEdit(i) {
  form.value = {
    id: i.id, name: i.name, category_id: i.category_id, price: toRupees(i.price), food_type: i.food_type, sold_by: i.sold_by || 'unit',
    outside_gst: i.outside_gst, description: i.description, sort_order: i.sort_order,
    outlet_price: i.outlet_price == null ? '' : toRupees(i.outlet_price), available: i.is_available,
    _hadOutlet: i.outlet_price != null || !i.is_available,
  }
}

async function save() {
  const f = form.value
  busy.value = true
  try {
    const body = {
      category_id: f.category_id, name: f.name, description: f.description, food_type: f.food_type,
      price: toPaise(f.price), sold_by: f.sold_by, outside_gst: f.outside_gst, sort_order: Number(f.sort_order) || 0,
    }
    let id = f.id
    if (id) await api(`/items/${id}`, { method: 'PUT', body })
    else id = (await api('/items', { method: 'POST', body })).id

    const wantsOutlet = f.outlet_price !== '' || !f.available
    if (wantsOutlet || f._hadOutlet) {
      await api(`/items/${id}/outlet`, {
        method: 'PUT',
        body: { price: f.outlet_price === '' ? null : toPaise(f.outlet_price), is_available: f.available },
      })
    }
    toast.ok('Item saved')
    form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function toggleAvailable(i) {
  const next = !i.is_available
  i.is_available = next // optimistic
  try {
    await api(`/items/${i.id}/outlet`, { method: 'PUT', body: { price: i.outlet_price, is_available: next } })
  } catch (e) { i.is_available = !next; toast.error(e.message) }
}

async function remove() {
  busy.value = true
  try {
    await api(`/items/${removing.value.id}`, { method: 'DELETE' })
    toast.ok('Item removed')
    removing.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Menu items</h1>
      <button class="btn" :disabled="!cats.length" @click="openNew">+ Add item</button>
    </div>

    <div v-if="!loading && !cats.length" class="card pad stack">
      <h3>Create a category first</h3>
      <p class="muted">Every item belongs to a category.</p>
      <router-link class="btn btn-sm" style="align-self:flex-start" to="/categories">Add categories</router-link>
    </div>

    <template v-else>
      <div class="row wrap">
        <input class="input search" v-model="search" placeholder="Search items..." />
      </div>
      <div class="chips">
        <button class="chip" :class="{ on: catFilter === 'all' }" @click="catFilter = 'all'">All ({{ items.length }})</button>
        <button v-for="c in cats" :key="c.id" class="chip" :class="{ on: catFilter === c.id }" @click="catFilter = c.id">{{ c.name }}</button>
      </div>

      <div class="card">
        <p v-if="loading" class="empty">Loading...</p>
        <p v-else-if="!shown.length" class="empty">{{ items.length ? 'No items match.' : 'No items yet. Add your first dish.' }}</p>
        <div v-else class="list">
          <div v-for="i in shown" :key="i.id" class="list-row">
            <span class="dot" :class="i.food_type" :title="i.food_type" />
            <div class="grow">
              <div class="title">{{ i.name }}</div>
              <div class="small muted">
                {{ i.category_name }}
                <span v-if="i.outside_gst"> · no GST</span>
                <span v-if="i.outlet_price != null"> · outlet price</span>
              </div>
            </div>
            <div class="bold">{{ formatINR(i.outlet_price ?? i.price) }}{{ i.sold_by === 'weight' ? ' / kg' : '' }}</div>
            <label class="row small" title="Available at this outlet">
              <span class="switch"><input type="checkbox" :checked="i.is_available" @change="toggleAvailable(i)" /><span /></span>
              <span class="hide-sm">{{ i.is_available ? 'Available' : 'Sold out' }}</span>
            </label>
            <div class="actions">
              <button class="btn btn-outline btn-sm" @click="openEdit(i)">Edit</button>
              <button class="btn btn-ghost btn-sm" @click="removing = i">Delete</button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <Modal v-if="form" :title="form.id ? 'Edit item' : 'New item'" wide @close="form = null">
      <form class="form-grid" id="itemform" @submit.prevent="save">
        <label class="field full"><span class="label">Item name</span>
          <input class="input" v-model="form.name" maxlength="120" required autofocus placeholder="e.g. Paneer Tikka" />
        </label>
        <label class="field"><span class="label">Category</span>
          <select class="input" v-model="form.category_id" required>
            <option v-for="c in cats" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
        </label>
        <label class="field"><span class="label">Price (₹){{ form.sold_by === 'weight' ? ' per 1 Kg' : '' }}</span>
          <input class="input" type="number" min="0" max="100000" step="0.01" inputmode="decimal" v-model="form.price" required />
          <span class="hint">Enter the menu price. GST is added on the bill, not here.</span>
        </label>
        <div class="field full"><span class="label">Type</span>
          <div class="seg">
            <button v-for="t in foodTypes" :key="t.v" type="button" :class="{ on: form.food_type === t.v }" @click="form.food_type = t.v">{{ t.t }}</button>
          </div>
        </div>
        <div class="field full"><span class="label">Sold by</span>
          <div class="seg" style="grid-template-columns: 1fr 1fr">
            <button type="button" :class="{ on: form.sold_by === 'unit' }" @click="form.sold_by = 'unit'">Piece / plate / glass</button>
            <button type="button" :class="{ on: form.sold_by === 'weight' }" @click="form.sold_by = 'weight'">By weight (price per 1 Kg)</button>
          </div>
          <span v-if="form.sold_by === 'weight'" class="hint">At billing the cashier enters the weight (100 g, 250 g, 500 g ...) or an amount, like "₹100 worth".</span>
        </div>
        <label class="field full"><span class="label">Description (optional)</span>
          <textarea class="input" v-model="form.description" maxlength="500" />
        </label>
        <label class="check full"><input type="checkbox" v-model="form.outside_gst" />
          <span>Outside GST (alcohol or packaged goods sold at MRP)</span>
        </label>

        <div class="full sub">
          <h3>This outlet only</h3>
          <div class="form-grid">
            <label class="field"><span class="label">Outlet price (₹)</span>
              <input class="input" type="number" min="0" step="0.01" inputmode="decimal" v-model="form.outlet_price" placeholder="Same as menu price" />
            </label>
            <label class="check"><input type="checkbox" v-model="form.available" /><span>Available to sell</span></label>
          </div>
        </div>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button class="btn" form="itemform" :disabled="busy">Save item</button>
      </template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete item" :message="`Remove &quot;${removing.name}&quot; from the menu? Past bills are not affected.`"
      confirm-text="Delete" :busy="busy" @confirm="remove" @close="removing = null" />
  </div>
</template>

<style scoped>
.search { max-width: 360px; }
.chips { display: flex; gap: 8px; overflow-x: auto; padding-bottom: 2px; }
.chip {
  padding: 7px 14px; border-radius: 999px; white-space: nowrap; cursor: pointer; font-weight: 600; min-height: 36px;
  background: var(--c-surface); border: 1px solid var(--c-border-strong);
}
.chip.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.seg { display: grid; grid-template-columns: repeat(4, 1fr); background: var(--c-secondary); border-radius: 10px; padding: 3px; gap: 3px; }
.seg button { border: 0; background: transparent; padding: 9px 4px; border-radius: 8px; font-weight: 600; cursor: pointer; min-height: 40px; }
.seg button.on { background: var(--c-active); color: var(--c-on-active); }
.sub { border-top: 1px solid var(--c-border); padding-top: 14px; display: flex; flex-direction: column; gap: 10px; }
/* veg / non-veg is shown by SHAPE so it works in black & white */
.dot { width: 14px; height: 14px; border: 2px solid var(--c-text); flex-shrink: 0; }
.dot.veg { border-radius: 2px; }
.dot.non_veg { border-radius: 50%; background: var(--c-text); }
.dot.egg { border-radius: 2px; background: var(--c-text-muted); }
.dot.none { border-style: dashed; border-radius: 2px; }
</style>
