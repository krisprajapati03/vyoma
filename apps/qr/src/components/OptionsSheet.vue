<script setup>
// Size, extras and how many, for one dish. The price shown is only a guide: the server prices the order itself.
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { X } from '@lucide/vue'
import { rupees } from '../rupees'
import DishPhoto from './DishPhoto.vue'
import FoodMark from './FoodMark.vue'
import QtyStepper from './QtyStepper.vue'

const props = defineProps({ item: { type: Object, required: true }, groups: { type: Array, default: () => [] }, showMark: Boolean })
const emit = defineEmits(['add', 'close'])

const sizes = computed(() => props.item.variants || [])
const itemGroups = computed(() => (props.item.group_ids || []).map((id) => props.groups.find((g) => g.id === id)).filter(Boolean))
const variantId = ref(sizes.value[0]?.id || '')
const picked = ref(Object.fromEntries(itemGroups.value.map((g) => [g.id, []]))) // group id -> chosen modifier ids
const qty = ref(1)

const variant = computed(() => sizes.value.find((v) => v.id === variantId.value))
const chosen = computed(() => itemGroups.value.flatMap((g) => g.modifiers.filter((m) => picked.value[g.id].includes(m.id))))
const price = computed(() => (variant.value ? variant.value.price : props.item.price) + chosen.value.reduce((n, m) => n + m.price, 0))

const has = (g, m) => picked.value[g.id].includes(m.id)
const full = (g, m) => g.max_select > 1 && picked.value[g.id].length >= g.max_select && !has(g, m)
function toggle(g, m) {
  const list = picked.value[g.id]
  if (g.max_select === 1) picked.value[g.id] = has(g, m) && !g.min_select ? [] : [m.id]
  else if (has(g, m)) list.splice(list.indexOf(m.id), 1)
  else if (list.length < g.max_select) list.push(m.id)
}
const missing = computed(() => { const g = itemGroups.value.find((x) => picked.value[x.id].length < x.min_select); return g ? `Choose ${g.name}` : '' })
const hint = (g) => (g.max_select === 1 ? (g.min_select ? 'choose one' : 'choose one if you like') : (g.min_select ? `at least ${g.min_select}, ` : '') + `up to ${g.max_select}`)
const add = () => emit('add', {
  variantId: variant.value?.id || '', variantName: variant.value?.name || '', qty: qty.value, price: price.value,
  modifierIds: chosen.value.map((m) => m.id), modifiers: chosen.value.map((m) => ({ name: m.name, price: m.price })),
})

const box = ref(null)
const onKey = (e) => { if (e.key === 'Escape') emit('close') }
onMounted(() => { document.addEventListener('keydown', onKey); box.value?.focus({ preventScroll: true }) })
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="overlay" @mousedown.self="emit('close')">
    <div ref="box" class="sheet" role="dialog" aria-modal="true" :aria-label="item.name" tabindex="-1">
      <header class="hd">
        <DishPhoto v-if="item.image" :src="item.image" :size="76" />
        <div class="grow"><div class="nm"><FoodMark v-if="showMark" :type="item.food_type" /><h2>{{ item.name }}</h2></div><p v-if="item.description" class="muted small">{{ item.description }}</p></div>
        <button class="close" aria-label="Close" @click="emit('close')"><X :size="20" /></button>
      </header>
      <div class="bd">
        <fieldset v-if="sizes.length">
          <legend>Size <span>· choose one</span></legend>
          <div class="sizes">
            <label v-for="v in sizes" :key="v.id" class="size" :class="{ on: variantId === v.id }"><input v-model="variantId" type="radio" name="size" :value="v.id" /><b>{{ v.name }}</b><span class="muted">{{ rupees(v.price) }}</span></label>
          </div>
        </fieldset>
        <fieldset v-for="g in itemGroups" :key="g.id">
          <legend>{{ g.name }} <span>· {{ hint(g) }}</span></legend>
          <label v-for="m in g.modifiers" :key="m.id" class="ex" :class="{ off: full(g, m) }">
            <input :type="g.max_select === 1 ? 'radio' : 'checkbox'" :name="'g' + g.id" :checked="has(g, m)" :disabled="full(g, m)" @click.prevent="toggle(g, m)" />
            <span class="grow">{{ m.name }}</span><span class="muted">{{ m.price ? '+ ' + rupees(m.price) : 'Free' }}</span>
          </label>
        </fieldset>
      </div>
      <footer class="ft">
        <QtyStepper class="big" :qty="qty" :name="item.name" @inc="qty < 10 && qty++" @dec="qty > 1 && qty--" />
        <button class="btn grow" :disabled="!!missing" @click="add">{{ missing || `Add ${qty} · ${rupees(price * qty)}` }}</button>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.overlay { position: fixed; inset: 0; z-index: 60; background: var(--c-overlay); display: grid; place-items: center; grid-template-columns: minmax(0, 1fr); padding: 16px; }
.sheet { width: min(480px, 100%); max-height: calc(100dvh - 32px); display: flex; flex-direction: column; overflow: hidden; }
.hd { display: flex; align-items: center; gap: 14px; padding: 20px 20px 4px; }
.nm { display: flex; align-items: flex-start; gap: 7px; margin-bottom: 3px; }
.nm .mark { margin-top: 3px; }
h2 { overflow-wrap: anywhere; }
.close { flex-shrink: 0; align-self: center; width: 44px; height: 44px; padding: 0; border: 0; border-radius: 14px; display: grid; place-items: center; background: var(--c-hover); cursor: pointer; }
.bd { overflow-y: auto; overscroll-behavior: contain; padding: 12px 20px 4px; display: flex; flex-direction: column; gap: 18px; }
fieldset { border: 0; margin: 0; padding: 0; min-width: 0; }
legend { padding: 0 0 8px; font-weight: 700; }
legend span { font-size: 13px; font-weight: 500; color: var(--c-text-muted); }
.sizes { display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); gap: 10px; }
.size { padding: 14px 16px; border-radius: 16px; border: 1px solid var(--c-border-strong); cursor: pointer; display: flex; flex-direction: column; overflow-wrap: anywhere; }
.size input { position: absolute; opacity: 0; }
.size.on { border-color: var(--c-active); box-shadow: inset 0 0 0 1px var(--c-active); background: color-mix(in srgb, var(--c-tint) 55%, var(--c-surface)); }
#app .size:has(input:focus-visible) { outline: 3px solid var(--c-accent-ink); outline-offset: 2px; }
.ex { display: flex; align-items: center; gap: 12px; min-height: 50px; padding: 4px 2px; border-bottom: 1px solid var(--c-border); cursor: pointer; }
.ex input { width: 22px; height: 22px; margin: 0; flex-shrink: 0; accent-color: var(--c-active); }
#app .ex input:focus-visible { outline: 3px solid var(--c-accent-ink); outline-offset: 2px; }
.ex.off { opacity: .5; cursor: default; }
.ft { display: flex; align-items: center; gap: 12px; padding: 14px 20px calc(22px + env(safe-area-inset-bottom)); }
.ft .big { height: 54px; border-radius: 16px; }
@media (max-width: 640px) { .overlay { align-items: end; padding: 0; } .sheet { width: 100%; max-height: 92dvh; } }
</style>
