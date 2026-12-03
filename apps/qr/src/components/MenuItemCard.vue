<script setup>
// One dish: text on the left, photo on the right with the ADD button sitting on the photo.
import { Plus, Minus } from '@lucide/vue'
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
    <div class="info">
      <span v-if="showMark && item.food_type !== 'none'" class="mark" :class="item.food_type" :title="item.food_type === 'non_veg' ? 'Non-veg' : item.food_type === 'egg' ? 'Contains egg' : 'Veg'"><i /></span>
      <h3 class="name">{{ item.name }}</h3>
      <div class="price">
        <span v-if="item.variants?.length" class="from">from </span>{{ formatINR(fromPrice(item)) }}<span v-if="item.sold_by === 'weight'" class="from"> / kg</span>
      </div>
      <p v-if="item.description" class="desc">{{ item.description }}</p>
    </div>

    <div v-if="item.image || showFrame" class="media">
      <button v-if="item.image" class="photo" :aria-label="'See ' + item.name" @click="emit('zoom')"><img :src="item.image" :alt="item.name" loading="lazy" /></button>
      <span v-else class="photo none" aria-hidden="true" />
      <div v-if="canOrder" class="act">
        <span v-if="item.sold_by === 'weight'" class="ask">Ask staff</span>
        <div v-else-if="qty && !hasOptions" class="stepper">
          <button aria-label="Remove one" @click="emit('dec')"><Minus :size="16" /></button>
          <b>{{ qty }}</b>
          <button aria-label="Add one more" @click="emit('inc')"><Plus :size="16" /></button>
        </div>
        <button v-else class="addbtn" @click="emit('add')">
          <template v-if="qty">{{ qty }} added</template><template v-else>ADD</template><Plus :size="14" />
        </button>
        <span v-if="hasOptions && item.sold_by !== 'weight'" class="custom">customisable</span>
      </div>
    </div>

    <!-- dish without any photo area: keep the button in the row -->
    <div v-else-if="canOrder" class="act inline">
      <span v-if="item.sold_by === 'weight'" class="ask">Ask staff</span>
      <div v-else-if="qty && !hasOptions" class="stepper">
        <button aria-label="Remove one" @click="emit('dec')"><Minus :size="16" /></button>
        <b>{{ qty }}</b>
        <button aria-label="Add one more" @click="emit('inc')"><Plus :size="16" /></button>
      </div>
      <button v-else class="addbtn" @click="emit('add')">
        <template v-if="qty">{{ qty }} added</template><template v-else>ADD</template><Plus :size="14" />
      </button>
      <span v-if="hasOptions && item.sold_by !== 'weight'" class="custom">customisable</span>
    </div>
  </article>
</template>

<style scoped>
.dish { display: flex; gap: 14px; padding: 16px; border-bottom: 1px solid var(--c-border); align-items: flex-start; }
.dish:last-child { border-bottom: 0; }
.info { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.name { font-size: 16px; font-weight: 700; line-height: 1.25; }
.price { font-weight: 700; font-size: 15px; }
.from { font-weight: 500; font-size: 12px; color: var(--c-text-muted); }
.desc { font-size: 13px; color: var(--c-text-muted); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }

/* FSSAI food marks: green dot = veg, red triangle = non-veg, amber dot = egg (colors come from palette.js) */
.mark { width: 16px; height: 16px; border: 1.5px solid var(--c-veg-mark); display: grid; place-items: center; border-radius: 3px; }
.mark i { width: 8px; height: 8px; border-radius: 50%; background: var(--c-veg-mark); }
.mark.non_veg { border-color: var(--c-non-veg-mark); }
.mark.non_veg i { background: var(--c-non-veg-mark); border-radius: 0; clip-path: polygon(50% 0, 100% 100%, 0 100%); }
.mark.egg { border-color: var(--c-egg-mark); }
.mark.egg i { background: var(--c-egg-mark); }

.media { position: relative; width: 116px; flex-shrink: 0; padding-bottom: 22px; }
.photo { display: block; width: 116px; height: 116px; border-radius: 16px; overflow: hidden; border: 1px solid var(--c-border); padding: 0; background: var(--c-secondary); cursor: pointer; }
.photo.none { border-style: dashed; cursor: default; }
.photo img { width: 100%; height: 100%; object-fit: cover; display: block; transition: transform .25s; }
.photo:active img { transform: scale(1.04); }
.act { position: absolute; left: 50%; bottom: 0; transform: translateX(-50%); display: flex; flex-direction: column; align-items: center; gap: 2px; width: 96px; }
.act.inline { position: static; transform: none; align-self: center; }
.addbtn, .stepper { height: 36px; width: 96px; border-radius: 10px; background: var(--c-surface); color: var(--c-text); border: 1.5px solid var(--c-border-strong); box-shadow: 0 2px 8px var(--c-shadow); font-weight: 800; font-size: 13px; letter-spacing: .3px; display: flex; align-items: center; justify-content: center; gap: 4px; cursor: pointer; }
.addbtn:active { transform: scale(.96); }
.stepper { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); justify-content: space-between; padding: 0 4px; }
.stepper button { width: 30px; height: 30px; background: transparent; color: inherit; border: 0; display: grid; place-items: center; cursor: pointer; border-radius: 8px; }
.stepper b { min-width: 16px; text-align: center; }
.ask { font-size: 12px; font-weight: 600; color: var(--c-text-muted); background: var(--c-surface); border: 1px dashed var(--c-border-strong); border-radius: 8px; padding: 6px 10px; }
.custom { font-size: 10px; color: var(--c-text-muted); }
</style>
