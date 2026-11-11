// Generates the PWA icons from the ONE color palette file (no color codes live here).
// Run automatically before dev/build:  node scripts/make-icons.mjs
import { mkdirSync, writeFileSync } from 'node:fs'
import { deflateSync } from 'node:zlib'
import { fileURLToPath } from 'node:url'
import { dirname, join, resolve } from 'node:path'
import { palette } from '../theme/palette.js'

// usage: node shared/vite/make-icons.mjs <output dir>   (run from inside an app folder)
const out = resolve(process.argv[2] || 'public/icons')
mkdirSync(out, { recursive: true })

const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16))
const BG = hex(palette.light.primary)
const FG = hex(palette.light.onPrimary)

// A bold "P" built from simple shapes on a 0..1 square.
function inP(x, y) {
  const stem = x >= 0.31 && x <= 0.43 && y >= 0.2 && y <= 0.8
  const top = x >= 0.31 && x <= 0.56 && y >= 0.2 && y <= 0.31
  const mid = x >= 0.31 && x <= 0.56 && y >= 0.5 && y <= 0.61
  const d = Math.hypot(x - 0.56, y - 0.405)
  const bowl = x >= 0.56 && d <= 0.205 && d >= 0.095
  return stem || top || mid || bowl
}

function crc32(buf) {
  let c, crc = ~0
  for (let n = 0; n < buf.length; n++) {
    c = (crc ^ buf[n]) & 0xff
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    crc = (crc >>> 8) ^ c
  }
  return ~crc >>> 0
}
function chunk(type, data) {
  const len = Buffer.alloc(4); len.writeUInt32BE(data.length)
  const td = Buffer.concat([Buffer.from(type), data])
  const crc = Buffer.alloc(4); crc.writeUInt32BE(crc32(td))
  return Buffer.concat([len, td, crc])
}

// scale < 1 shrinks the glyph (maskable icons need a safe zone); rounded draws rounded corners.
function png(size, { scale = 1, rounded = false } = {}) {
  const raw = Buffer.alloc((size * 4 + 1) * size)
  const SS = 3
  for (let py = 0; py < size; py++) {
    raw[py * (size * 4 + 1)] = 0
    for (let px = 0; px < size; px++) {
      let cover = 0, alpha = 0
      for (let sy = 0; sy < SS; sy++) for (let sx = 0; sx < SS; sx++) {
        const x = (px + (sx + 0.5) / SS) / size
        const y = (py + (sy + 0.5) / SS) / size
        let inside = true
        if (rounded) {
          const r = 0.18
          const cx = Math.min(Math.max(x, r), 1 - r), cy = Math.min(Math.max(y, r), 1 - r)
          inside = Math.hypot(x - cx, y - cy) <= r
        }
        if (inside) alpha++
        const gx = (x - 0.5) / scale + 0.5, gy = (y - 0.5) / scale + 0.5
        if (inside && inP(gx, gy)) cover++
      }
      const n = SS * SS
      const t = alpha ? cover / alpha : 0
      const o = py * (size * 4 + 1) + 1 + px * 4
      raw[o] = Math.round(BG[0] + (FG[0] - BG[0]) * t)
      raw[o + 1] = Math.round(BG[1] + (FG[1] - BG[1]) * t)
      raw[o + 2] = Math.round(BG[2] + (FG[2] - BG[2]) * t)
      raw[o + 3] = Math.round((alpha / n) * 255)
    }
  }
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(size, 0); ihdr.writeUInt32BE(size, 4)
  ihdr[8] = 8; ihdr[9] = 6 // 8-bit RGBA
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', ihdr), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0)),
  ])
}

writeFileSync(join(out, 'icon-192.png'), png(192, { rounded: true }))
writeFileSync(join(out, 'icon-512.png'), png(512, { rounded: true }))
writeFileSync(join(out, 'maskable-512.png'), png(512, { scale: 0.7 })) // full-bleed, glyph in safe zone
writeFileSync(join(out, 'apple-touch-icon.png'), png(180, { scale: 0.8 }))
console.log('PWA icons written to', out)
