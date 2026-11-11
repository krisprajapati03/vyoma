// Items sold by weight (sweets, pedas): the order line stores grams.
export const formatWeight = (g) => (g >= 1000 ? `${+(g / 1000).toFixed(3)} kg` : `${g} g`)

// "2 ×" for normal items, "250 g" for weighed ones: what to print in front of the item name.
export const lineQty = (it) => (it.weight_g ? formatWeight(it.weight_g) : `${it.qty} ×`)
