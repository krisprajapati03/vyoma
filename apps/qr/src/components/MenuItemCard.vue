<script setup>
// One dish as a card: photo, name, short text, price, and "Add" (or a stepper once it is in the order).
import { rupees } from '../rupees'
import DishPhoto from './DishPhoto.vue'
import FoodMark from './FoodMark.vue'
import QtyStepper from './QtyStepper.vue'

defineProps({
  item: { type: Object, required: true },
  qty: { type: Number, default: 0 },
  canOrder: Boolean,
  showFrame: Boolean,                           // some dishes have photos: keep the cards lined up
  showMark: { type: Boolean, default: true },   // false for a pure-veg restaurant
})
const emit = defineEmits(['add', 'dec', 'zoom'])
const fromPrice = (i) => (i.variants?.length ? Math.min(...i.variants.map((v) => v.price)) : i.price)
</script>

<template>
  <article class="dish kard">
    <button v-if="item.image" class="photo" :aria-label="'See ' + item.name" @click="emit('zoom')"><DishPhoto :src="item.image" /></button>
    <DishPhoto v-else-if="showFrame" />
    <div class="info">
      <div class="name"><FoodMark v-if="showMark" :type="item.food_type" /><h3>{{ item.name }}</h3></div>
      <p v-if="item.description" class="desc">{{ item.description }}</p>
      <div class="buy">
        <span class="price"><span v-if="item.variants?.length" class="from">from </span>{{ rupees(fromPrice(item)) }}<span v-if="item.sold_by === 'weight'" class="from"> / kg</span></span>
        <template v-if="canOrder">
          <span v-if="item.sold_by === 'weight'" class="from">Ask staff</span>
          <QtyStepper v-else-if="qty" :qty="qty" :name="item.name" @inc="emit('add')" @dec="emit('dec')" />
          <button v-else class="add" :aria-label="'Add ' + item.name" @click="emit('add')">Add</button>
        </template>
      </div>
    </div>
  </article>
</template>

<style scoped>
.dish { display: flex; align-items: center; gap: 14px; padding: 12px; }
.photo { flex-shrink: 0; padding: 0; border: 0; background: transparent; cursor: pointer; border-radius: 15px; }
.info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.name { display: flex; align-items: flex-start; gap: 7px; }
.name .mark { margin-top: 3px; }
#app h3 { font-family: inherit; font-size: 15px; font-weight: 700; letter-spacing: 0; line-height: 1.35; overflow-wrap: anywhere; }
.desc { font-size: 13px; color: var(--c-text-muted); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.buy { min-height: 44px; margin-top: 4px; display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.price { font-weight: 700; }
.from { font-size: 13px; font-weight: 400; color: var(--c-text-muted); }
.add { min-width: 76px; min-height: 44px; border: 0; border-radius: 12px; background: var(--c-tint); color: var(--c-tint-ink); font-weight: 700; cursor: pointer; transition: transform .15s var(--qr-ease); }
.add:active { transform: scale(.95); }
@media (max-width: 359px) { .dish { gap: 10px; padding: 10px; } .dish :deep(.ph) { width: 68px !important; height: 68px !important; } }
</style>
