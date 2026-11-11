// Live events from the server (Server-Sent Events). EventSource cannot send an Authorization header,
// so we first ask for a one-time ticket, then connect. After a drop we reconnect with a NEW ticket.
import { api } from './client.js'

export function openStream(onEvent, onStatus) {
  let es = null
  let stopped = false
  let retry = 0
  let timer = null

  async function connect() {
    if (stopped) return
    try {
      const { ticket } = await api('/stream/ticket', { method: 'POST' })
      if (stopped) return
      es = new EventSource('/api/stream?ticket=' + encodeURIComponent(ticket))
      es.onopen = () => { retry = 0; onStatus?.(true) }
      es.onmessage = (m) => { try { onEvent(JSON.parse(m.data)) } catch { /* ignore a broken message */ } }
      es.onerror = () => { onStatus?.(false); es?.close(); schedule() }
    } catch {
      onStatus?.(false)
      schedule()
    }
  }
  function schedule() {
    if (stopped) return
    retry = Math.min(retry + 1, 6)
    timer = setTimeout(connect, 1000 * retry)
  }

  connect()
  return () => { stopped = true; clearTimeout(timer); es?.close() }
}

// A short double beep without any sound file (needs one tap on the page first, a browser rule).
let ctx = null
export function beep() {
  try {
    ctx ||= new (window.AudioContext || window.webkitAudioContext)()
    if (ctx.state === 'suspended') ctx.resume()
    ;[0, 0.22].forEach((delay) => {
      const o = ctx.createOscillator()
      const g = ctx.createGain()
      o.frequency.value = 880
      g.gain.value = 0.15
      o.connect(g); g.connect(ctx.destination)
      o.start(ctx.currentTime + delay)
      o.stop(ctx.currentTime + delay + 0.15)
    })
  } catch { /* sound is optional */ }
}
