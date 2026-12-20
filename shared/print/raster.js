// Same builder API as EscPos (escpos.js), but text is drawn on a canvas with a real sans-serif font and
// sent to the printer as a 1-bit image (GS v 0). The printer's built-in dot font is thin and prints faded
// on many 80mm printers; a drawn bold sans font prints dark and clear.
import { EscPos } from './escpos.js'

const ESC = 0x1b
const GS = 0x1d
const FAMILY = 'Verdana, "Segoe UI", Arial, "Noto Sans", sans-serif'
const THRESHOLD = 185 // higher = darker print (anti-aliased grey pixels turn black)
const BAND = 96 // image rows per GS v 0 command; small bands suit printers with little buffer

export const canRaster = () => typeof document !== 'undefined' && !!document.createElement

export class RasterPos {
  constructor(width = 48) {
    this.width = width === 32 ? 32 : 48
    this.W = this.width === 32 ? 384 : 576 // printable dots
    this.base = this.width === 32 ? 20 : 24 // body font px
    this.cols = this.width
    this.raster = true
    this.bytes = []
    this.ops = []
    this.al = 'left'
    this.isBold = false
    this.sw = 1
    this.sh = 1
    this.ctx = document.createElement('canvas').getContext('2d')
    this.bytes.push(ESC, 0x40)
  }

  // ---- state ----
  align(a) { this.al = a === 'center' ? 'center' : a === 'right' ? 'right' : 'left'; return this }
  bold(on = true) { this.isBold = on; return this }
  size(w = 1, h = 1) { this.sw = w; this.sh = h; return this }
  normal() { return this.size(1, 1).bold(false).align('left') }
  get px() { return Math.round(this.base * (this.sw >= 2 ? 1.8 : this.sh >= 2 ? 1.3 : 1)) }
  font() { return `${this.isBold ? 'bold ' : ''}${this.px}px ${FAMILY}` }
  measure(s) { this.ctx.font = this.font(); return this.ctx.measureText(s).width }

  // ---- wrapping ----
  wrapPx(s, maxW) {
    const out = []
    for (const para of String(s ?? '').split('\n')) {
      let line = ''
      for (const word of para.split(' ')) {
        let w = word
        while (w && this.measure(w) > maxW && w.length > 1) { // break one very long word
          let n = w.length - 1
          while (n > 1 && this.measure(w.slice(0, n)) > maxW) n--
          if (line) { out.push(line); line = '' }
          out.push(w.slice(0, n))
          w = w.slice(n)
        }
        if (!line) line = w
        else if (this.measure(line + ' ' + w) <= maxW) line += ' ' + w
        else { out.push(line); line = w }
      }
      out.push(line)
    }
    return out
  }

  // ---- drawing ops (laid out when flushed) ----
  addRow(cells) { // cells: [{ t, x, w, a }] in px, all with the current font
    const font = this.font()
    const px = this.px
    const wrapped = cells.map((c) => this.wrapPx(c.t, c.w))
    const n = Math.max(1, ...wrapped.map((x) => x.length))
    const lh = Math.round(px * 1.3)
    this.ops.push({ kind: 'text', font, px, lh, n, cells, wrapped })
    return this
  }
  println(s = '') {
    const w = this.W - 8
    const font = this.font()
    const px = this.px
    const lh = Math.round(px * 1.3)
    for (const t of this.wrapPx(s, w)) this.ops.push({ kind: 'text', font, px, lh, n: 1, cells: [{ x: 4, w, a: this.al }], wrapped: [[t]] })
    return this
  }
  para(s) { return this.println(s) }
  text(s) { return this.println(s) }
  line(left, right = '') {
    const r = String(right ?? '')
    const rw = r ? Math.ceil(this.measure(r)) + 12 : 0
    const parts = this.wrapPx(left, this.W - 8 - rw)
    parts.forEach((p, i) => {
      const last = i === parts.length - 1
      const cells = [{ t: p, x: 4, w: this.W - 8, a: 'left' }]
      if (last && r) cells.push({ t: r, x: 4, w: this.W - 8, a: 'right' })
      this.addRow(cells)
    })
    return this
  }
  // cells: [{ t, w (fraction of the width), a }]
  row(cells) {
    const gutter = 8
    let x = 4
    const total = this.W - 8
    const out = cells.map((c) => {
      const cw = Math.round(c.w * total)
      const cell = { t: c.t ?? '', x, w: cw - gutter, a: c.a || 'left' }
      x += cw
      return cell
    })
    return this.addRow(out)
  }
  row3(name, qty, amount, qtyW = 6, amtW = 10) {
    if (amtW === 0) return this.row([{ t: name, w: 0.8 }, { t: qty, w: 0.2, a: 'right' }])
    return this.row([{ t: name, w: 0.52 }, { t: qty, w: 0.14, a: 'right' }, { t: amount, w: 0.34, a: 'right' }])
  }
  rule(ch = '-') { this.ops.push({ kind: 'rule', solid: ch === '=', lh: 14 }); return this }
  feed(n = 1) { return this.raw(ESC, 0x64, Math.min(n, 255)) }
  cut() { return this.feed(3).raw(GS, 0x56, 0x42, 0x03) }
  openDrawer() { return this.raw(ESC, 0x70, 0x00, 0x32, 0x32) }

  // raw bytes (QR, cut, drawer): draw what is pending first so the order on paper is kept
  raw(...b) { this.flush(); for (const x of b) this.bytes.push(x & 0xff); return this }
  qr(data, size = 6) {
    this.flush()
    const e = new EscPos(this.width)
    e.bytes = []
    e.qr(data, size)
    this.bytes.push(...e.bytes)
    return this
  }

  flush() {
    if (!this.ops.length) return this
    const ops = this.ops
    this.ops = []
    const H = ops.reduce((s, o) => s + (o.kind === 'rule' ? o.lh : o.lh * o.n), 0) + 4
    const cv = document.createElement('canvas')
    cv.width = this.W
    cv.height = H
    const c = cv.getContext('2d', { willReadFrequently: true })
    c.fillStyle = '#fff'
    c.fillRect(0, 0, this.W, H)
    c.fillStyle = '#000'
    c.textBaseline = 'middle'
    let y = 2
    for (const o of ops) {
      if (o.kind === 'rule') {
        c.fillRect(4, y + o.lh / 2 - 1, this.W - 8, o.solid ? 3 : 2)
        if (!o.solid) { // dashed look: blank every few dots
          c.fillStyle = '#fff'
          for (let x = 12; x < this.W; x += 14) c.fillRect(x, y + o.lh / 2 - 1, 4, 2)
          c.fillStyle = '#000'
        }
        y += o.lh
        continue
      }
      c.font = o.font
      for (let i = 0; i < o.n; i++) {
        o.cells.forEach((cell, k) => {
          const t = o.wrapped[k][i]
          if (!t) return
          const tw = c.measureText(t).width
          const x = cell.a === 'right' ? cell.x + cell.w - tw : cell.a === 'center' ? cell.x + (cell.w - tw) / 2 : cell.x
          c.fillText(t, x, y + o.lh / 2)
        })
        y += o.lh
      }
    }
    const img = c.getImageData(0, 0, this.W, H).data
    const wb = this.W / 8
    for (let top = 0; top < H; top += BAND) {
      const h = Math.min(BAND, H - top)
      this.bytes.push(GS, 0x76, 0x30, 0x00, wb & 0xff, wb >> 8, h & 0xff, h >> 8)
      for (let r = top; r < top + h; r++) {
        for (let b = 0; b < wb; b++) {
          let v = 0
          for (let k = 0; k < 8; k++) {
            const i = (r * this.W + b * 8 + k) * 4
            const g = img[i] * 0.299 + img[i + 1] * 0.587 + img[i + 2] * 0.114
            if (g < THRESHOLD) v |= 0x80 >> k
          }
          this.bytes.push(v)
        }
      }
    }
    return this
  }

  toBytes() { this.flush(); return Uint8Array.from(this.bytes) }
  toBase64() {
    let bin = ''
    const b = this.toBytes()
    for (let i = 0; i < b.length; i += 0x8000) bin += String.fromCharCode.apply(null, b.subarray(i, i + 0x8000))
    return btoa(bin)
  }
}
