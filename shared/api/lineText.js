// The size and add-ons chosen on an order line, as one short text: "Half, + Extra cheese, + Jain".
// Lines from the server carry variant_name and modifiers [{name, price}].
export const lineExtras = (it) =>
  [it.variant_name || it.variantName, ...((it.modifiers || it.mods || []).map((m) => '+ ' + m.name))].filter(Boolean).join(', ')
