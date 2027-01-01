<script setup>
/**
 * Add-on groups ("Extra toppings", "Spice level"...). A group is made once and then ticked on every item it
 * applies to (Menu items > edit item). Sizes (Half / Full) are set per item, on the item itself.
 */
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { formatINR, toPaise, toRupees } from '@shared/api/money'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'

const toast = useToast()
const groups = ref([])
const loading = ref(true)
const form = ref(null)
const removing = ref(null)
const busy = ref(false)

async function load() {
  loading.value = true
  try { groups.value = await api('/modifier-groups') } catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

function openNew() {
  form.value = { name: '', required: false, max_select: 1, modifiers: [{ id: '', name: '', price: '' }, { id: '', name: '', price: '' }] }
}
function openEdit(g) {
  form.value = {
    id: g.id, name: g.name, required: g.min_select > 0, max_select: g.max_select,
    modifiers: g.modifiers.map((m) => ({ id: m.id, name: m.name, price: m.price ? toRupees(m.price) : '' })),
  }
}
const addOption = () => form.value.modifiers.push({ id: '', name: '', price: '' })
const removeOption = (i) => form.value.modifiers.splice(i, 1)

async function save() {
  const f = form.value
  const mods = f.modifiers.filter((m) => m.name.trim() || m.price !== '')
  busy.value = true
  try {
    const body = {
      name: f.name,
      min_select: f.required ? 1 : 0,
      max_select: Math.max(1, Number(f.max_select) || 1),
      modifiers: mods.map((m) => ({ id: m.id || '', name: m.name, price: m.price === '' ? 0 : toPaise(m.price) })),
    }
    if (f.id) await api(`/modifier-groups/${f.id}`, { method: 'PUT', body })
    else await api('/modifier-groups', { method: 'POST', body })
    toast.ok('Add-on group saved')
    form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function remove() {
  busy.value = true
  try {
    await api(`/modifier-groups/${removing.value.id}`, { method: 'DELETE' })
    toast.ok('Group removed')
    removing.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

const rule = (g) => (g.min_select > 0 ? 'Must choose' : 'Optional') + (g.max_select > 1 ? `, up to ${g.max_select}` : ', pick one')
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Add-ons</h1>
      <button class="btn" @click="openNew">+ Add group</button>
    </div>
    <p class="muted">Extras a customer can add to a dish, like extra cheese or spice level. Make a group here, then tick it on the items it belongs to.</p>

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <p v-else-if="!groups.length" class="empty">No add-on groups yet.</p>
      <div v-else class="list">
        <div v-for="g in groups" :key="g.id" class="list-row">
          <div class="grow">
            <div class="title">{{ g.name }}</div>
            <div class="small muted">{{ rule(g) }} · used on {{ g.item_count }} item{{ g.item_count === 1 ? '' : 's' }}</div>
            <div class="small muted opts">{{ g.modifiers.map((m) => m.name + (m.price ? ' +' + formatINR(m.price) : '')).join(' · ') }}</div>
          </div>
          <div class="actions">
            <button class="btn btn-outline btn-sm" @click="openEdit(g)">Edit</button>
            <button class="btn btn-ghost btn-sm" @click="removing = g">Delete</button>
          </div>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit add-on group' : 'New add-on group'" wide @close="form = null">
      <form class="form-grid" id="groupform" @submit.prevent="save">
        <label class="field full"><span class="label">Group name</span>
          <input class="input" v-model="form.name" maxlength="60" required autofocus placeholder="e.g. Extra toppings" />
        </label>
        <label class="check"><input type="checkbox" v-model="form.required" /><span>Customer must choose</span></label>
        <label class="field"><span class="label">Most they can choose</span>
          <input class="input" type="number" min="1" max="40" v-model="form.max_select" />
          <span class="hint">1 = pick one (like spice level). More = tick several.</span>
        </label>

        <div class="full sub">
          <h3>Options</h3>
          <div v-for="(m, i) in form.modifiers" :key="i" class="opt-row">
            <input class="input" v-model="m.name" maxlength="50" placeholder="Option, e.g. Extra cheese" aria-label="Option name" />
            <input class="input price" type="number" min="0" max="100000" step="0.01" inputmode="decimal" v-model="m.price" placeholder="₹ extra" aria-label="Extra price" />
            <button type="button" class="btn btn-ghost btn-sm" aria-label="Remove option" :disabled="form.modifiers.length <= 1" @click="removeOption(i)">✕</button>
          </div>
          <button type="button" class="btn btn-outline btn-sm add" :disabled="form.modifiers.length >= 40" @click="addOption">+ Add option</button>
          <p class="hint">Leave the price empty for a free option. The price is added on top of the item (or size) price.</p>
        </div>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button class="btn" form="groupform" :disabled="busy">Save group</button>
      </template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete group" :message="`Remove &quot;${removing.name}&quot;? It is taken off ${removing.item_count} item(s). Past bills are not affected.`"
      confirm-text="Delete" :busy="busy" @confirm="remove" @close="removing = null" />
  </div>
</template>

<style scoped>
.opts { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.opt-row { display: grid; grid-template-columns: 1fr 120px auto; gap: 8px; align-items: center; }
.add { align-self: flex-start; }
.sub { border-top: 1px solid var(--c-border); padding-top: 14px; display: flex; flex-direction: column; gap: 10px; }
</style>
