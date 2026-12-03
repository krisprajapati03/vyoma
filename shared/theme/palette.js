/**
 * ONE FILE TO CHANGE ALL COLORS.
 * ------------------------------------------------------------
 * Every screen (POS, Waiter, Kitchen, Admin, CRM, QR menu) reads colors
 * from CSS variables that are generated from this file.
 * Never write a color code (#fff, rgb(), etc.) anywhere else.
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

/** camelCase -> --c-camel-case */
const toVar = (key) => '--c-' + key.replace(/[A-Z]/g, (m) => '-' + m.toLowerCase())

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
