<script setup>
// One dish as a row: photo, name and price, round-cornered "+" (or a stepper) on the right.
import { Plus, Minus, Utensils } from '@lucide/vue'
import { formatINR } from '@shared/api/money'

defineProps({
  item: { type: Object, required: true },
  qty: { type: Number, default: 0 },
  canOrder: Boolean,
  hasOptions: Boolean,
  showFrame: Boolean,
  showMark: { type: Boolean, default: true },   // false for a pure-veg restaurant
})
const emit = defineEmits(['add', 'inc', 'dec', 'zoom'])
const fromPrice = (i) => (i.variants?.length ? Math.min(...i.variants.map((v) => v.price)) : i.price)
</script>

<template>
  <article class="dish">
    <button v-if="item.image" class="photo" :aria-label="'See ' + item.name" @click="emit('zoom')"><img :src="item.image" :alt="item.name" loading="lazy" /></button>
    <span v-else-if="showFrame" class="photo none" aria-hidden="true"><Utensils :size="22" :stroke-width="1.5" /></span>

    <div class="info">
      <h3 class="name">{{ item.name }}</h3>
      <p v-if="item.description" class="desc">{{ item.description }}</p>
      <div class="price">
        <span v-if="showMark && item.food_type !== 'none'" class="mark" :class="item.food_type" role="img" :aria-label="item.food_type === 'non_veg' ? 'Non-veg' : item.food_type === 'egg' ? 'Contains egg' : 'Veg'"><i /></span>
        <span><span v-if="item.variants?.length" class="from">from </span>{{ formatINR(fromPrice(item)) }}<span v-if="item.sold_by === 'weight'" class="from"> / kg</span></span>
      </div>
    </div>

    <template v-if="canOrder">
      <span v-if="item.sold_by === 'weight'" class="ask">Ask staff</span>
      <div v-else-if="qty && !hasOptions" class="stepper">
        <button :aria-label="'Remove one ' + item.name" @click="emit('dec')"><Minus :size="16" /></button>
        <b>{{ qty }}</b>
        <button :aria-label="'Add one more ' + item.name" @click="emit('inc')"><Plus :size="16" /></button>
      </div>
      <button v-else class="plus" :aria-label="'Add ' + item.name" @click="emit('add')">
        <Plus :size="20" /><span v-if="qty" class="n">{{ qty }}</span>
      </button>
    </template>
  </article>
</template>

<style scoped>
.dish { display: flex; align-items: center; gap: 12px; padding: 14px 0; border-bottom: 1px solid var(--c-border); }
.photo { flex-shrink: 0; display: grid; place-items: center; width: 76px; height: 76px; border-radius: 14px; overflow: hidden; border: 0; padding: 0; background: var(--c-secondary); cursor: pointer; }
.photo.none { background: var(--qr-rail); color: var(--c-text-faint); cursor: default; }
.photo img { width: 100%; height: 100%; object-fit: cover; display: block; }
.info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.name { font-size: 15px; font-weight: 600; line-height: 1.3; overflow-wrap: anywhere; }
.desc { font-size: 13px; line-height: 1.4; color: var(--c-text-muted); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.price { display: flex; align-items: center; gap: 7px; font-weight: 600; font-size: 15px; }
.from { font-size: 13px; font-weight: 400; color: var(--c-text-muted); }

/* FSSAI food marks: green dot = veg, red triangle = non-veg, amber dot = egg (colors come from palette.js) */
.mark { flex-shrink: 0; width: 15px; height: 15px; border: 1.5px solid var(--c-veg-mark); display: inline-grid; place-items: center; border-radius: 3px; }
.mark i { width: 7px; height: 7px; border-radius: 50%; background: var(--c-veg-mark); }
.mark.non_veg { border-color: var(--c-non-veg-mark); }
.mark.non_veg i { background: var(--c-non-veg-mark); border-radius: 0; clip-path: polygon(50% 0, 100% 100%, 0 100%); }
.mark.egg { border-color: var(--c-egg-mark); }
.mark.egg i { background: var(--c-egg-mark); }

.plus { position: relative; flex-shrink: 0; width: 40px; height: 40px; border: 0; border-radius: 12px; display: grid; place-items: center; background: var(--c-primary); color: var(--c-on-primary); cursor: pointer; transition: transform .15s var(--qr-ease); }
.plus:active { transform: scale(.92); }
.n { position: absolute; top: -7px; right: -7px; min-width: 20px; height: 20px; padding: 0 5px; border-radius: 10px; display: grid; place-items: center; font-size: 12px; font-weight: 700; background: var(--c-surface); color: var(--c-text); border: 1px solid var(--c-border-strong); }
.stepper { flex-shrink: 0; height: 40px; display: flex; align-items: center; border-radius: 12px; background: var(--c-primary); color: var(--c-on-primary); }
.stepper button { width: 34px; height: 40px; border: 0; background: transparent; color: inherit; display: grid; place-items: center; cursor: pointer; }
.stepper b { min-width: 14px; text-align: center; }
.stepper button:focus-visible { outline-color: var(--c-on-primary) !important; outline-offset: -4px !important; }
.ask { flex-shrink: 0; font-size: 13px; color: var(--c-text-muted); }

@media (max-width: 359px) {
  .photo { width: 60px; height: 60px; }
  .stepper button { width: 30px; }
}
</style>
