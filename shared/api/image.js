// Menu photos: the owner picks any photo from the phone / computer; it is shrunk HERE (max 800px, JPEG)
// so the upload is small (about 60-150 KB) and the customer's phone loads the menu fast.
// Returns { base64, preview } where preview is a data URL for showing it straight away.
export async function shrinkPhoto(file, max = 800, quality = 0.82) {
  if (!file || !/^image\//.test(file.type)) throw new Error('Choose a photo (JPG, PNG or WebP)')
  if (file.size > 25 * 1024 * 1024) throw new Error('That photo is too big. Choose one under 25 MB')
  let bmp
  try { bmp = await createImageBitmap(file) } catch { throw new Error('This photo cannot be read. Try another one') }
  const scale = Math.min(1, max / Math.max(bmp.width, bmp.height))
  const w = Math.max(1, Math.round(bmp.width * scale))
  const h = Math.max(1, Math.round(bmp.height * scale))
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  // JPEG has no see-through parts: paint the paper color first so a transparent PNG does not turn black
  const paper = getComputedStyle(document.body).getPropertyValue('--c-paper').trim()
  if (paper) { ctx.fillStyle = paper; ctx.fillRect(0, 0, w, h) }
  ctx.drawImage(bmp, 0, 0, w, h)
  bmp.close?.()
  const preview = canvas.toDataURL('image/jpeg', quality)
  return { base64: preview.split(',')[1], preview }
}
