// Hardware barcode scanners act like a keyboard: they "type" the code very fast and finish with Enter.
// A person cannot type that fast, so a burst of keys with tiny gaps that ends in Enter is a scan.
// No library and no camera needed; it works with any USB or Bluetooth scanner.

const MAX_GAP_MS = 50   // a scanner sends a key every few ms; people are far slower than this
const MIN_LENGTH = 4    // barcodes are never shorter (the server enforces 4 to 40 characters)

/**
 * Listens on the whole window. `canScan()` is asked at the moment of a scan: return false to let the keys behave
 * normally (feature off, a pop-up is open ...). Returns a function that stops listening.
 */
export function listenForScans(onScan, canScan = () => true) {
  let buf = ''
  let last = 0
  let burst = true // every gap inside the current buffer was fast

  function reset() { buf = ''; burst = true }

  function onKey(e) {
    if (e.ctrlKey || e.altKey || e.metaKey || e.isComposing) return
    const now = performance.now()
    if (e.key === 'Enter') {
      const code = buf
      const isScan = burst && code.length >= MIN_LENGTH && now - last <= MAX_GAP_MS * 2
      reset()
      if (!isScan || !canScan()) return
      e.preventDefault()
      e.stopPropagation()
      removeTyped(code)
      onScan(code)
      return
    }
    if (e.key.length !== 1) return // Shift, arrows ... do not break a scan
    if (buf && now - last > MAX_GAP_MS) reset() // too slow: this is a person typing
    if (buf) burst = burst && now - last <= MAX_GAP_MS
    buf += e.key
    last = now
  }

  // the scanned digits also landed in the focused box (Search item, a note ...): take them out again
  function removeTyped(code) {
    const el = document.activeElement
    if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) return
    if (!el.value.endsWith(code)) return
    el.value = el.value.slice(0, -code.length)
    el.dispatchEvent(new Event('input', { bubbles: true }))
  }

  window.addEventListener('keydown', onKey, true)
  return () => window.removeEventListener('keydown', onKey, true)
}

let audio
// a short beep: high for "added", low for "problem" (so the cashier does not need to look at the screen)
export function beep(ok = true) {
  try {
    audio = audio || new (window.AudioContext || window.webkitAudioContext)()
    const o = audio.createOscillator()
    const g = audio.createGain()
    o.frequency.value = ok ? 1100 : 300
    g.gain.value = 0.08
    o.connect(g)
    g.connect(audio.destination)
    o.start()
    o.stop(audio.currentTime + (ok ? 0.08 : 0.25))
  } catch { /* no sound is fine */ }
}
