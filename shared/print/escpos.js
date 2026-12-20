// ESC/POS byte builder for thermal receipt printers (80mm = 48 columns, 58mm = 32 columns).
// Pure JS, no dependencies. Text is made ASCII-safe because cheap printers only know a basic code page.
// No colors exist on a thermal printer: emphasis is bold, size and rules.

const ESC = 0x1b
const GS = 0x1d

// Rupee sign and other symbols a basic code page cannot print.
export function asciiSafe(s) {
  return String(s ?? '')
    .replace(/₹/g, 'Rs.')
    .replace(/[×✕]/g, 'x')
    .replace(/[‘’]/g, "'")
    .replace(/[“”]/g, '"')
    .replace(/[–—]/g, '-')
    .replace(/ /g, ' ')
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[^\x20-\x7e]/g, '')
}

export class EscPos {
  constructor(width = 48) {
    this.width = width === 32 ? 32 : 48
    this.bytes = []
    this.double = false // double width halves the columns
    this.init()
  }

  raw(...b) { for (const x of b) this.bytes.push(x & 0xff); return this }
  get cols() { return this.double ? Math.floor(this.width / 2) : this.width }

  init() { return this.raw(ESC, 0x40, ESC, 0x74, 0x00) } // reset + code page 437
  align(a) { return this.raw(ESC, 0x61, a === 'center' ? 1 : a === 'right' ? 2 : 0) }
  bold(on = true) { return this.raw(ESC, 0x45, on ? 1 : 0) }
  // size: 1 = normal, 2 = double (width and/or height)
  size(w = 1, h = 1) {
    this.double = w >= 2
    return this.raw(GS, 0x21, ((Math.min(w, 2) - 1) << 4) | (Math.min(h, 2) - 1))
  }
  normal() { return this.size(1, 1).bold(false).align('left') }

  text(s) {
    const t = asciiSafe(s)
    for (let i = 0; i < t.length; i++) this.bytes.push(t.charCodeAt(i))
    return this
  }
  println(s = '') { return this.text(s).raw(0x0a) }

  // wrap long text to the current columns
  wrap(s, cols = this.cols) {
    const out = []
    for (const para of asciiSafe(s).split('\n')) {
      let line = ''
      for (const word of para.split(' ')) {
        let w = word
        while (w.length > cols) {
          if (line) { out.push(line); line = '' }
          out.push(w.slice(0, cols))
          w = w.slice(cols)
        }
        if (!line) line = w
        else if ((line + ' ' + w).length <= cols) line += ' ' + w
        else { out.push(line); line = w }
      }
      out.push(line)
    }
    return out
  }
  para(s) { for (const l of this.wrap(s)) this.println(l); return this }

  // "left ........ right" on one line; the left part wraps when it is too long
  line(left, right = '') {
    const r = asciiSafe(right)
    const room = Math.max(4, this.cols - r.length - 1)
    const parts = this.wrap(left, room)
    parts.forEach((p, i) => {
      if (i === parts.length - 1) this.println(p + ' '.repeat(Math.max(1, this.cols - p.length - r.length)) + r)
      else this.println(p)
    })
    return this
  }

  // item row: name (wraps) + qty column + amount column on the first line
  row3(name, qty, amount, qtyW = 6, amtW = 10) {
    const q = asciiSafe(qty).slice(0, qtyW)
    const a = asciiSafe(amount).slice(0, amtW)
    const nameW = Math.max(6, this.cols - qtyW - amtW - 2)
    const parts = this.wrap(name, nameW)
    parts.forEach((p, i) => {
      if (i === 0) this.println(p.padEnd(nameW) + ' ' + q.padStart(qtyW) + ' ' + a.padStart(amtW))
      else this.println(p)
    })
    return this
  }

  // columns: cells = [{ t, w (fraction of the width), a: 'left'|'right' }]; each cell wraps inside its column
  row(cells) {
    const ws = cells.map((c) => Math.max(3, Math.floor(c.w * this.cols)))
    ws[ws.length - 1] += this.cols - ws.reduce((a, b) => a + b, 0)
    const wrapped = cells.map((c, i) => this.wrap(c.t ?? '', ws[i] - 1))
    const n = Math.max(1, ...wrapped.map((x) => x.length))
    for (let r = 0; r < n; r++) {
      const line = cells.map((c, i) => {
        const s = (wrapped[i][r] || '').slice(0, ws[i] - 1)
        return c.a === 'right' ? s.padStart(ws[i] - 1) + ' ' : s.padEnd(ws[i])
      }).join('')
      this.println(line.trimEnd())
    }
    return this
  }

  rule(ch = '-') { return this.println(ch.repeat(this.cols)) }
  feed(n = 1) { return this.raw(ESC, 0x64, Math.min(n, 255)) }
  cut() { return this.feed(3).raw(GS, 0x56, 0x42, 0x03) } // feed, then partial cut
  openDrawer() { return this.raw(ESC, 0x70, 0x00, 0x32, 0x32) }

  // Native QR code. size 1..16 (dot size), error correction M.
  qr(data, size = 6) {
    const d = asciiSafe(data)
    if (!d) return this
    const n = Math.min(16, Math.max(1, size))
    const len = d.length + 3
    this.align('center')
    this.raw(GS, 0x28, 0x6b, 0x04, 0x00, 0x31, 0x41, 0x32, 0x00) // model 2
    this.raw(GS, 0x28, 0x6b, 0x03, 0x00, 0x31, 0x43, n) // module size
    this.raw(GS, 0x28, 0x6b, 0x03, 0x00, 0x31, 0x45, 0x31) // error correction M
    this.raw(GS, 0x28, 0x6b, len & 0xff, (len >> 8) & 0xff, 0x31, 0x50, 0x30)
    for (let i = 0; i < d.length; i++) this.bytes.push(d.charCodeAt(i))
    this.raw(GS, 0x28, 0x6b, 0x03, 0x00, 0x31, 0x51, 0x30) // print
    this.raw(0x0a)
    return this.align('left')
  }

  toBytes() { return Uint8Array.from(this.bytes) }
  toBase64() {
    let bin = ''
    const b = this.toBytes()
    for (let i = 0; i < b.length; i += 0x8000) bin += String.fromCharCode.apply(null, b.subarray(i, i + 0x8000))
    return btoa(bin)
  }
}
