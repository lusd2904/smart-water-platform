import * as THREE from 'three'

const cache = new Map()
const isLowGpu = (opts = {}) => opts.lowGpu === true
function seeded(seed) { let s = seed >>> 0; return () => ((s = (s * 1664525 + 1013904223) >>> 0) / 4294967296) }
function canvasTexture(key, opts = {}) {
  const low = isLowGpu(opts), size = low ? 128 : (opts.size || 512), cacheKey = `${key}:${size}`
  if (cache.has(cacheKey)) return cache.get(cacheKey)
  const canvas = document.createElement('canvas'); canvas.width = canvas.height = size
  const ctx = canvas.getContext('2d', { alpha: false })
  if (!ctx) throw new Error('Canvas 2D context is unavailable')
  const rnd = seeded(key.split('').reduce((a, c) => a + c.charCodeAt(0), 17) + size)
  const fill = (color) => { ctx.fillStyle = color; ctx.fillRect(0, 0, size, size) }
  switch (key) {
    case 'concreteWallTex': case 'concreteTopTex': {
      fill(key === 'concreteTopTex' ? '#879cb0' : '#a2b5c7')
      const n = low ? 450 : 2600
      for (let i = 0; i < n; i++) { const v = Math.floor(110 + rnd() * 90); ctx.fillStyle = `rgba(${v},${v + 8},${v + 16},${0.025 + rnd() * 0.09})`; ctx.fillRect(rnd() * size, rnd() * size, 1 + rnd() * 3, 1 + rnd() * 3) }
      if (key === 'concreteWallTex') { ctx.strokeStyle = 'rgba(52,78,104,.22)'; ctx.lineWidth = Math.max(1, size / 512); for (let y = size * .34; y < size; y += size * .34) { ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(size, y); ctx.stroke() } }
      break
    }
    case 'asphaltRoadTex': case 'parkingLotTex': {
      fill('#172a40'); for (let i = 0; i < (low ? 500 : 3000); i++) { const v = 30 + Math.floor(rnd() * 55); ctx.fillStyle = `rgba(${v},${v + 18},${v + 36},${0.12 + rnd() * .22})`; ctx.fillRect(rnd() * size, rnd() * size, 1 + rnd() * 4, 1 + rnd() * 2) }
      if (key === 'parkingLotTex') { ctx.strokeStyle = '#7dd3fc'; ctx.lineWidth = size / 120; ctx.beginPath(); ctx.moveTo(size * .1, size * .15); ctx.lineTo(size * .1, size * .85); ctx.moveTo(size * .9, size * .15); ctx.lineTo(size * .9, size * .85); ctx.stroke() }
      break
    }
    case 'crosswalkTex': { fill('#172a40'); ctx.fillStyle = '#bae6fd'; const bars = low ? 5 : 8; for (let i = 0; i < bars; i++) ctx.fillRect(i * size / bars + size / (bars * 5), 0, size / (bars * 2), size); break }
    case 'grassTex': case 'stoneSlopeTex': {
      fill(key === 'grassTex' ? '#133548' : '#2a4156'); const n = low ? 350 : 2200
      for (let i = 0; i < n; i++) { const x = rnd() * size, y = rnd() * size; if (key === 'grassTex') { ctx.strokeStyle = rnd() > .5 ? 'rgba(45,176,196,.24)' : 'rgba(8,34,54,.42)'; ctx.beginPath(); ctx.moveTo(x, y); ctx.lineTo(x + (rnd() - .5) * 5, y - 2 - rnd() * 8); ctx.stroke() } else { ctx.fillStyle = `rgba(18,36,54,${.14 + rnd() * .28})`; ctx.beginPath(); ctx.arc(x, y, 1 + rnd() * 5, 0, Math.PI * 2); ctx.fill() } } break
    }
    case 'corrugatedSteelTex': { fill('#9eacb2'); ctx.fillStyle = 'rgba(240,247,248,.22)'; for (let x = 0; x < size; x += size / 16) ctx.fillRect(x, 0, size / 45, size); ctx.fillStyle = 'rgba(33,52,61,.12)'; for (let x = size / 32; x < size; x += size / 16) ctx.fillRect(x, 0, size / 80, size); break }
    case 'solarPanelTex': { fill('#15283a'); ctx.fillStyle = '#24445d'; ctx.fillRect(size * .025, size * .025, size * .95, size * .95); ctx.strokeStyle = 'rgba(116,180,209,.65)'; ctx.lineWidth = Math.max(1, size / 300); for (let x = size * .1; x < size; x += size * .2) { ctx.beginPath(); ctx.moveTo(x, size * .03); ctx.lineTo(x, size * .97); ctx.stroke() } for (let y = size * .08; y < size; y += size * .23) { ctx.beginPath(); ctx.moveTo(size * .03, y); ctx.lineTo(size * .97, y); ctx.stroke() } break }
    case 'waterRippleTex': { fill('#397e8a'); ctx.strokeStyle = 'rgba(220,249,246,.3)'; const n = low ? 90 : 360; for (let i = 0; i < n; i++) { const x = rnd() * size, y = rnd() * size; ctx.beginPath(); ctx.ellipse(x, y, 3 + rnd() * 18, 1 + rnd() * 4, rnd() * .25, 0, Math.PI * 2); ctx.stroke() } break }
    case 'masonryTex': { fill('#77746d'); ctx.strokeStyle = '#454640'; ctx.lineWidth = Math.max(2, size / 100); const h = size / 5; for (let y = 0; y <= size; y += h) { ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(size, y); ctx.stroke(); const offset = (Math.floor(y / h) % 2) * size / 4; for (let x = -size; x < size * 2; x += size / 2) { ctx.beginPath(); ctx.moveTo(x + offset, y); ctx.lineTo(x + offset, y + h); ctx.stroke() } } break }
    default: throw new Error(`Unknown realistic texture: ${key}`)
  }
  const texture = new THREE.CanvasTexture(canvas)
  texture.name = key; texture.colorSpace = THREE.SRGBColorSpace; texture.wrapS = texture.wrapT = THREE.RepeatWrapping
  texture.anisotropy = low ? 1 : 4; texture.needsUpdate = true; cache.set(cacheKey, texture); return texture
}
export const concreteWallTex = (opts) => canvasTexture('concreteWallTex', opts)
export const concreteTopTex = (opts) => canvasTexture('concreteTopTex', opts)
export const asphaltRoadTex = (opts) => canvasTexture('asphaltRoadTex', opts)
export const crosswalkTex = (opts) => canvasTexture('crosswalkTex', opts)
export const parkingLotTex = (opts) => canvasTexture('parkingLotTex', opts)
export const grassTex = (opts) => canvasTexture('grassTex', opts)
export const stoneSlopeTex = (opts) => canvasTexture('stoneSlopeTex', opts)
export const corrugatedSteelTex = (opts) => canvasTexture('corrugatedSteelTex', opts)
export const solarPanelTex = (opts) => canvasTexture('solarPanelTex', opts)
export const waterRippleTex = (opts) => canvasTexture('waterRippleTex', opts)
export const masonryTex = (opts) => canvasTexture('masonryTex', opts)
export function disposeRealisticTextures() { for (const texture of cache.values()) texture.dispose(); cache.clear() }
export function getRealisticTextureCacheSize() { return cache.size }
