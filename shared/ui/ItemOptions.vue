<script setup>
/**
 * Choose the size (Half / Full) and add-ons (extra cheese, spice level) of one menu item.
 * Used by the POS, the waiter screen and the customer QR menu.
 * item: a menu item { name, price, variants:[{id,name,price}], group_ids:[...] }
 * groups: the menu's modifier_groups [{ id, name, min_select, max_select, modifiers:[{id,name,price}] }]
 * Emits "add" with { variantId, variantName, modifierIds, modifiers:[{name,price}], price } where price is ONE piece
 * with size and add-ons included (only a guide: the server prices the order itself).
 */
import { ref, computed } from 'vue'
import { formatINR } from '../api/money.js'
import Modal from './Modal.vue'

const props = defineProps({ item: { type: Object, required: true }, groups: { type: Array, default: () => [] } })
const emit = defineEmits(['add', 'close'])

const itemGroups = computed(() => props.item.group_ids.map((id) => props.groups.find((g) => g.id === id)).filter(Boolean))
const hasSizes = computed(() => props.item.variants.length > 0)

const variantId = ref(hasSizes.value && props.item.variants.length === 1 ? props.item.variants[0].id : '')
const picked = ref(Object.fromEntries(itemGroups.value.map((g) => [g.id, []])))  // group id -> chosen modifier ids

const variant = computed(() => props.item.variants.find((v) => v.id === variantId.value))
const basePrice = computed(() => (hasSizes.value ? variant.value?.price || 0 : props.item.price))
const chosen = computed(() => itemGroups.value.flatMap((g) => g.modifiers.filter((m) => picked.value[g.id].includes(m.id))))
const price = computed(() => basePrice.value + chosen.value.reduce((n, m) => n + m.price, 0))

function toggle(g, m) {
  const list = picked.value[g.id]
  const at = list.indexOf(m.id)
  if (g.max_select === 1) { picked.value[g.id] = at >= 0 && g.min_select === 0 ? [] : [m.id]; return }
  if (at >= 0) list.splice(at, 1)
  else if (list.length < g.max_select) list.push(m.id)
}
const missing = computed(() => {
  if (hasSizes.value && !variant.value) return 'Choose a size'
  const g = itemGroups.value.find((x) => picked.value[x.id].length < x.min_select)
  return g ? `Choose ${g.name}` : ''
})
const hint = (g) => (g.max_select === 1 ? (g.min_select ? 'Choose one' : 'Optional, choose one') : `${g.min_select ? 'Choose at least ' + g.min_select + ', ' : 'Optional, '}up to ${g.max_select}`)

function add() {
  emit('add', {
    variantId: variant.value?.id || '', variantName: variant.value?.name || '',
    modifierIds: chosen.value.map((m) => m.id), modifiers: chosen.value.map((m) => ({ name: m.name, price: m.price })), price: price.value,
  })
}
</script>

<template>
  <Modal :title="item.name" @close="emit('close')">
    <div class="stack">
      <section v-if="hasSizes" class="stack">
        <h3>Size <span class="req">required</span></h3>
        <label v-for="v in item.variants" :key="v.id" class="opt" :class="{ on: variantId === v.id }">
          <input type="radio" name="size" :value="v.id" v-model="variantId" />
          <span class="grow">{{ v.name }}</span><b>{{ formatINR(v.price) }}</b>
        </label>
      </section>

      <section v-for="g in itemGroups" :key="g.id" class="stack">
        <h3>{{ g.name }} <span class="hint">{{ hint(g) }}</span></h3>
        <label v-for="m in g.modifiers" :key="m.id" class="opt" :class="{ on: picked[g.id].includes(m.id), off: g.max_select > 1 && picked[g.id].length >= g.max_select && !picked[g.id].includes(m.id) }">
          <input :type="g.max_select === 1 ? 'radio' : 'checkbox'" :name="'g' + g.id" :checked="picked[g.id].includes(m.id)" @click.prevent="toggle(g, m)" />
          <span class="grow">{{ m.name }}</span><span v-if="m.price" class="muted">+ {{ formatINR(m.price) }}</span>
        </label>
      </section>
    </div>
    <template #footer>
      <button class="btn btn-outline" @click="emit('close')">Cancel</button>
      <button class="btn grow" :disabled="!!missing" @click="add">{{ missing || 'Add · ' + formatINR(price) }}</button>
    </template>
  </Modal>
</template>

<style scoped>
.req { font-size: 11px; font-weight: 600; color: var(--c-text-muted); margin-left: 6px; }
.opt { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border: 1px solid var(--c-border-strong); border-radius: 10px; cursor: pointer; min-height: 44px; }
.opt.on { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.opt.on .muted { color: inherit; opacity: .8; }
.opt.off { opacity: .45; }
.opt input { width: 18px; height: 18px; accent-color: var(--c-primary); flex-shrink: 0; }
.grow { flex: 1; min-width: 0; }
</style>
