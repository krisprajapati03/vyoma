/**
 * ONE FILE TO CHANGE ALL COLORS.
 * ------------------------------------------------------------
 * Every screen (POS, Waiter, Kitchen, Admin, CRM, QR menu) reads colors
 * from CSS variables that are generated from this file.
 * Never write a color code (#fff, rgb(), etc.) anywhere else.
 * One exception is DATA: each restaurant picks its own QR menu colour in Admin (see qrAccents / accentVars below).
 * In CSS use:   color: var(--c-text);   background: var(--c-surface);
 *
 * Current palette: Black / Gray / White. The only colors are the 5 table-card colors (tableBlank ... tablePrinted).
 */

export const palette = {
  light: {
    // page + surfaces
    bg: '#f4f4f5',          // app background
    surface: '#ffffff',     // cards, panels, modals
    surfaceAlt: '#fafafa',  // table rows, subtle panels
    // borders
    border: '#e4e4e7',
    borderStrong: '#d4d4d8',
    // text
    text: '#18181b',        // main text
    textMuted: '#71717a',   // secondary text
    textFaint: '#a1a1aa',   // placeholders, disabled
    // brand / primary action (black button, white text)
    primary: '#18181b',
    primaryHover: '#27272a',
    onPrimary: '#ffffff',
    // secondary action (gray button)
    secondary: '#e4e4e7',
    secondaryHover: '#d4d4d8',
    onSecondary: '#18181b',
    // selected / active item
    active: '#18181b',
    onActive: '#ffffff',
    // hover background for lists and menus
    hover: '#f0f0f1',
    // overlay behind modals
    overlay: 'rgba(0, 0, 0, 0.45)',
    // TABLE CARDS ONLY (like Petpooja): the one place where color is allowed
    tableBlank: '#fafafa',      // free table (drawn with a dashed border)
    tableRunning: '#bfdbfe',    // order running, nothing cooking (blue)
    tableKot: '#fde68a',        // KOT sent, kitchen is cooking (yellow)
    tableAttention: '#fed7aa',  // a KOT is ready to serve / a QR order is waiting (orange)
    tablePrinted: '#bbf7d0',    // bill printed or requested (green)
    // VEG / NON-VEG MARKS ONLY (FSSAI food marks on the menus): green veg, red non-veg, amber egg
    vegMark: '#0f8a3c',
    nonVegMark: '#d32f2f',
    eggMark: '#d97706',
    // thermal bill preview is always black on white (it is paper)
    paper: '#ffffff',
    paperInk: '#000000',
    // shadow
    shadow: 'rgba(0, 0, 0, 0.08)',
  },

  dark: {
    bg: '#09090b',
    surface: '#18181b',
    surfaceAlt: '#1f1f23',
    border: '#27272a',
    borderStrong: '#3f3f46',
    text: '#fafafa',
    textMuted: '#a1a1aa',
    textFaint: '#71717a',
    primary: '#fafafa',
    primaryHover: '#e4e4e7',
    onPrimary: '#18181b',
    secondary: '#27272a',
    secondaryHover: '#3f3f46',
    onSecondary: '#fafafa',
    active: '#fafafa',
    onActive: '#18181b',
    hover: '#222226',
    overlay: 'rgba(0, 0, 0, 0.65)',
    tableBlank: '#1f1f23',
    tableRunning: '#1e3a5f',
    tableKot: '#5b4a10',
    tableAttention: '#7c3a12',
    tablePrinted: '#14532d',
    vegMark: '#22c55e',
    nonVegMark: '#ef4444',
    eggMark: '#f59e0b',
    paper: '#ffffff',
    paperInk: '#000000',
    shadow: 'rgba(0, 0, 0, 0.5)',
  },
}

/** Colours offered in Admin > Outlet & GST for the customer QR menu (any other colour can be picked too). */
export const qrAccents = [
  { name: 'Terracotta', hex: '#c2470a' },
  { name: 'Tomato', hex: '#c8102e' },
  { name: 'Rose', hex: '#be185d' },
  { name: 'Aubergine', hex: '#6d28d9' },
  { name: 'Ocean', hex: '#1d4ed8' },
  { name: 'Teal', hex: '#0f766e' },
  { name: 'Curry leaf', hex: '#15803d' },
  { name: 'Turmeric', hex: '#eab308' },
  { name: 'Coffee', hex: '#6f4e37' },
  { name: 'Black', hex: '#18181b' },
  { name: 'Harbour', hex: '#0077b6' },
]

// ---- readable colours from ANY picked colour (WCAG contrast) ----
const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))
const toHex = (c) => '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')
const mix = (a, b, t) => toHex(rgb(a).map((v, i) => v + (rgb(b)[i] - v) * t))
const lum = (hex) => {
  const [r, g, b] = rgb(hex).map((v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4 })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
export const contrast = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((m, n) => n - m); return (x + 0.05) / (y + 0.05) }

/**
 * CSS variables for a picked colour in one theme. Buttons use the exact colour with black or white text, whichever
 * reads better; text in the colour (--c-accent-ink) is darkened / lightened until it is readable on the page.
 */
export function accentVars(hex, mode = 'light') {
  const p = palette[mode]
  const toward = mode === 'dark' ? palette.light.surface : palette.light.text
  let ink = hex
  for (let t = 0.05; contrast(ink, p.surface) < 4.6 && t <= 1; t += 0.05) ink = mix(hex, toward, t)
  const fill = contrast(hex, p.surface) < 1.5 ? ink : hex // e.g. black on the dark theme, white on the light one
  const on = contrast(fill, palette.light.surface) >= contrast(fill, palette.light.text) ? palette.light.surface : palette.light.text
  return {
    '--c-primary': fill, '--c-primary-hover': mix(fill, on, 0.12), '--c-on-primary': on,
    '--c-active': fill, '--c-on-active': on, '--c-accent-ink': ink,
  }
}

// The QR menu in "Harbour" blue uses these hand-picked shades; every other colour gets its shades from qrVars below.
const harbour = {
  hex: '#0077b6', deep: '#03045e', bright: '#48cae4', bg: '#f4fbfd', tint: '#caf0f8', tintInk: '#004b78', photo: '#ddf3f9',
  border: '#d5e6ee', borderStrong: '#b9d3e0', text: '#0b1440', textMuted: '#4c5d78',
}
const until = (c, toward, ok) => { let x = c; for (let t = 0.05; !ok(x) && t <= 1; t += 0.05) x = mix(c, toward, t); return x }

/** Every shade of the QR menu (dark header, page, cards, soft buttons) made from the ONE colour picked in Admin. */
export function qrVars(hex, mode = 'light') {
  const white = palette.light.surface, black = palette.light.paperInk, p = palette[mode]
  const h = hex.toLowerCase() === harbour.hex ? harbour : null
  const deep = h?.deep || until(hex, black, (c) => contrast(c, white) >= 10)
  const v = mode === 'dark' ? {
    deep: mix(deep, black, 0.35), bright: h?.bright || mix(hex, white, 0.55), bg: mix(p.bg, hex, 0.05), surface: mix(p.surface, hex, 0.06), tint: mix(p.surface, hex, 0.3), photo: mix(p.surface, hex, 0.16),
    border: mix(p.border, hex, 0.12), borderStrong: mix(p.borderStrong, hex, 0.15), text: p.text, textMuted: p.textMuted, hover: mix(p.surface, hex, 0.14),
    ok: '#12381f', okInk: '#b9efc9', warn: '#4a3507', warnInk: '#ffe2a3',
  } : {
    deep, bright: h?.bright || mix(hex, white, 0.55), bg: h?.bg || mix(white, hex, 0.04), surface: white, tint: h?.tint || mix(white, hex, 0.15), photo: h?.photo || mix(white, hex, 0.1),
    border: h?.border || mix(white, hex, 0.16), borderStrong: h?.borderStrong || mix(white, hex, 0.32), text: h?.text || mix(deep, p.text, 0.7), textMuted: h?.textMuted || mix(mix(deep, p.text, 0.7), white, 0.3), hover: h?.bg || mix(white, hex, 0.06),
    ok: '#d6f2df', okInk: '#0b5a2b', warn: '#ffe9bf', warnInk: '#6b4100',
  }
  v.onDeep = white
  v.onDeepMuted = mix(v.deep, white, 0.82)
  v.onBright = contrast(v.bright, deep) >= 4.5 ? deep : black
  v.tintInk = mode === 'dark' ? p.text : h?.tintInk || until(hex, black, (c) => contrast(c, v.tint) >= 5.5)
  return { ...accentVars(hex, mode), ...Object.fromEntries(Object.entries(v).map(([k, x]) => [toVar(k), x])) }
}
export const qrDefault = harbour.hex // before the restaurant's own colour is known

/** QR menu only: paints the whole page in the colour the restaurant picked. */
export function applyAccent(hex) {
  if (!/^#[0-9a-f]{6}$/i.test(hex || '')) return
  let el = document.getElementById('app-accent')
  if (!el) {
    el = document.createElement('style')
    el.id = 'app-accent'
    document.head.appendChild(el)
  }
  const css = (sel, vars) => sel + '{' + Object.entries(vars).map(([k, v]) => k + ':' + v).join(';') + '}'
  el.textContent = css(':root', qrVars(hex, 'light')) + css(':root[data-theme="dark"]', qrVars(hex, 'dark'))
  // the phone's own title bar continues the dark header
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', qrVars(hex, document.documentElement.dataset.theme)['--c-deep'])
}

/** camelCase -> --c-camel-case */
function toVar(key) { return '--c-' + key.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase()) }

function cssBlock(selector, colors) {
  const lines = Object.entries(colors).map(([k, v]) => `  ${toVar(k)}: ${v};`)
  return `${selector} {\n${lines.join('\n')}\n}`
}

/** Builds the full CSS text for both themes. */
export function buildThemeCss() {
  return [
    cssBlock(':root', palette.light),
    cssBlock(':root[data-theme="dark"]', palette.dark),
  ].join('\n\n')
}

/** Injects the palette into the page. Called once at app start. */
export function applyPalette() {
  let el = document.getElementById('app-palette')
  if (!el) {
    el = document.createElement('style')
    el.id = 'app-palette'
    document.head.appendChild(el)
  }
  el.textContent = buildThemeCss()
}

export function setTheme(mode) {
  const m = mode === 'dark' ? 'dark' : 'light'
  document.documentElement.dataset.theme = m
  // phone browser / installed-app title bar follows the theme
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.setAttribute('content', palette[m].surface)
  try { localStorage.setItem('theme', m) } catch (_) { /* ignore */ }
}

export function initTheme() {
  let mode = 'light'
  try { mode = localStorage.getItem('theme') || 'light' } catch (_) { /* ignore */ }
  setTheme(mode)
}
