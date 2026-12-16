// 三维 HTML 标签层：每帧投影 + 贪心避让（上移错层 + 引线）、避开舞台上的浮动面板（blockers），支持 CSS 缩放容器（ScreenFit）
import * as THREE from 'three'
const _v = new THREE.Vector3()
const _corner = new THREE.Vector3()
const _boxRect = (box, camera, width, height) => {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity
  for (let i = 0; i < 8; i++) {
    _corner.set(i & 1 ? box.max.x : box.min.x, i & 2 ? box.max.y : box.min.y, i & 4 ? box.max.z : box.min.z).project(camera)
    if (_corner.z < -1 || _corner.z > 1) continue
    const x = (_corner.x + 1) * width / 2, y = (1 - _corner.y) * height / 2
    minX = Math.min(minX, x); maxX = Math.max(maxX, x); minY = Math.min(minY, y); maxY = Math.max(maxY, y)
  }
  return minX === Infinity ? null : { x: minX, y: minY, w: maxX - minX, h: maxY - minY }
}

const THEME_KEY = 'sw-platform:twin3d-theme:v1'
const THEME_EVENT = 'sw:twin3d-theme'
const STYLE_ID = 't3-label-theme-style'

const DAY_THEME_CSS = `
.t3-labels.is-day .t3-label .t3-label-box{
  color:#f8fcff;
  background:rgba(10,31,64,.90);
  background:linear-gradient(180deg,rgba(12,38,76,.92),rgba(8,26,56,.90));
  border:1px solid rgba(147,213,255,.72);
  box-shadow:0 4px 14px rgba(8,24,52,.28),0 1px 3px rgba(8,24,52,.22),inset 0 1px 0 rgba(255,255,255,.16);
  -webkit-backdrop-filter:blur(8px) saturate(135%);
  backdrop-filter:blur(8px) saturate(135%);
  text-shadow:none;
  -webkit-font-smoothing:antialiased;
  text-rendering:optimizeLegibility;
}
.t3-labels.is-day .t3-label .t3-label-box b{color:#ffffff;font-weight:600;}
.t3-labels.is-day .t3-label .t3-label-box span,
.t3-labels.is-day .t3-label .t3-label-box small{color:#d3ebff;}
.t3-labels.is-day .t3-label .t3-label-stem{
  background:linear-gradient(180deg,rgba(12,52,98,.92),rgba(14,78,138,.36));
  box-shadow:0 0 2px rgba(255,255,255,.45);
}
.t3-labels.is-day .t3-label .t3-label-stem::after{
  background:#0b4a82;
  box-shadow:0 0 0 1.5px rgba(255,255,255,.85),0 1px 4px rgba(8,24,52,.35);
}
.t3-labels.is-day .t3-label.t3-lb-unit .l2{color:#d3ebff;}
.t3-labels.is-day .t3-label.t3-lb-unit .l2 b{color:#7dd3fc;}
.t3-labels.is-day .t3-label.t3-lb-unit .l2 .dv{color:#b8dcfa;}
.t3-labels.is-day .t3-label.t3-lb-unit .flt{color:#ffffff;background:#e11d48;}
.t3-labels.is-day .t3-label.t3-lb-unit .flt.is-clear{
  color:#dff3ff;
  background:rgba(125,211,252,.20);
  border:1px solid rgba(125,211,252,.32);
}
.t3-labels.is-day .t3-label.t3-lb-aux .t3-label-box{
  background:rgba(10,31,64,.90);
  color:#e6f4ff;
  border-color:rgba(125,211,252,.65);
}
.t3-labels.is-day .t3-label.t3-lb-aux .t3-label-stem{background:rgba(12,52,98,.78);}
.t3-labels.is-day .t3-label.t3-lb-eq .t3-label-box{
  background:rgba(10,31,64,.90);
  color:#f0f8ff;
  border-color:rgba(147,213,255,.62);
}
.t3-labels.is-day .t3-label.is-sel .t3-label-box,
.t3-labels.is-day .t3-label.t3-lb-eq.is-sel .t3-label-box{
  background:rgba(8,76,146,.95);
  border-color:#bae6fd;
  box-shadow:0 6px 18px rgba(8,36,78,.38),0 0 0 1px rgba(186,230,253,.45);
}
.t3-labels.is-day .t3-label.is-patrol .t3-label-box{
  border-color:#fcd34d;
  box-shadow:0 6px 18px rgba(180,120,12,.32),0 0 0 1px rgba(252,211,77,.45);
}
.t3-labels.is-day .t3-label.wp3-overview .t3-label-box span{color:#86efac;}
.t3-labels.is-day .t3-label.is-alarm .t3-label-box,
.t3-labels.is-day .t3-label.wp3-alarm .t3-label-box,
.t3-labels.is-day .t3-label.dma3d-isolated .t3-label-box,
.t3-labels.is-day .t3-label.dma3d-alarm-label .t3-label-box,
.t3-labels.is-day .t3-label.dma3d-valve-alert .t3-label-box,
.t3-labels.is-day .t3-label.city3d-event-label .t3-label-box{
  background:rgba(88,18,30,.94);
  border-color:rgba(251,113,133,.88);
  color:#fff1f2;
  box-shadow:0 4px 16px rgba(127,29,29,.34),inset 0 1px 0 rgba(255,255,255,.16);
}
.t3-labels.is-day .t3-label.wp3-alarm .t3-label-box span{color:#fecdd3;}
.t3-labels.is-day .t3-label.q3d-alert-label .t3-label-box{
  background:rgba(68,34,14,.94);
  border-color:rgba(251,191,36,.82);
  color:#fef3c7;
}
.t3-labels.is-day .t3-label.city3d-zone-label .t3-label-box{
  background:rgba(12,34,68,.90);
  border-color:rgba(251,191,36,.58);
  color:#f8fcff;
}
.t3-labels.is-day .t3-label.city3d-zone-label small{color:#fde68a;}
.t3-labels.is-day .t3-label.city3d-water-label .t3-label-box{
  border:0;
  background:transparent;
  box-shadow:none;
  -webkit-backdrop-filter:none;
  backdrop-filter:none;
  color:#0b3c68;
  font-weight:600;
  text-shadow:0 1px 3px rgba(255,255,255,.92),0 0 6px rgba(255,255,255,.85);
}
`

function normalizeTheme(val) {
  if (val && typeof val === 'object') val = val.theme ?? val.mode ?? val.value
  const s = String(val || '').trim().toLowerCase()
  return (s === 'night' || s === 'dark') ? 'night' : 'day'
}

function readStoredTheme() {
  try {
    if (typeof sessionStorage === 'undefined') return 'day'
    return normalizeTheme(sessionStorage.getItem(THEME_KEY) || 'day')
  } catch {
    return 'day'
  }
}

function copilotSafeBlocker(el, width, height) {
  if (!(width > 0 && height > 0)) return null
  let safeW = 200
  let safeH = 60
  if (typeof document !== 'undefined' && typeof getComputedStyle === 'function') {
    const cs = getComputedStyle(document.documentElement)
    const w = parseFloat(cs.getPropertyValue('--hud-copilot-safe-w'))
    const h = parseFloat(cs.getPropertyValue('--hud-copilot-safe-h'))
    if (Number.isFinite(w) && w > 0) safeW = w
    if (Number.isFinite(h) && h > 0) safeH = h
    const bar = document.querySelector('.hud-copilot-bar')
    if (bar && el) {
      const br = bar.getBoundingClientRect()
      const er = el.getBoundingClientRect()
      if (br.width > 0 && br.height > 0 && er.width > 0 && er.height > 0) {
        const scaleX = er.width / width || 1
        const scaleY = er.height / height || 1
        const bx = (br.left - er.left) / scaleX
        const by = (br.top - er.top) / scaleY
        const bw = br.width / scaleX
        const bh = br.height / scaleY
        const x = Math.max(0, Math.min(bx, (width - safeW) / 2))
        const y = Math.max(0, Math.min(by, height - safeH))
        const right = Math.max(bx + bw, (width + safeW) / 2)
        const bottom = Math.max(by + bh, height)
        return { x: Math.round(x), y: Math.round(y), w: Math.round(right - x), h: Math.round(bottom - y) }
      }
    }
  }
  const w = Math.min(width, safeW)
  const h = Math.min(height, safeH)
  return { x: Math.round((width - w) / 2), y: Math.max(0, Math.round(height - h)), w, h }
}

function ensureThemeStyle() {
  if (typeof document === 'undefined' || !document.head) return
  if (document.getElementById(STYLE_ID)) return
  const style = document.createElement('style')
  style.id = STYLE_ID
  style.textContent = DAY_THEME_CSS
  document.head.appendChild(style)
}

export class LabelLayer {
  constructor(onChange = () => {}) {
    this.el = document.createElement('div'); this.el.className = 't3-labels'
    this.items = []; this.visible = true; this.onChange = onChange; this.disposed = false
    ensureThemeStyle()
    this.theme = readStoredTheme()
    this.setTheme(this.theme, false)
    this._onTheme = event => {
      if (this.disposed) return
      const detail = event?.detail
      const raw = typeof detail === 'string'
        ? detail
        : (detail && typeof detail === 'object' ? (detail.theme ?? detail.mode ?? detail.value) : undefined)
      const next = raw !== undefined && raw !== null && raw !== '' ? normalizeTheme(raw) : readStoredTheme()
      this.setTheme(next)
    }
    if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
      window.addEventListener(THEME_EVENT, this._onTheme)
    }
  }
  setTheme(theme, notify = true) {
    const next = normalizeTheme(theme)
    const changed = this.theme !== next
    this.theme = next
    if (this.el) {
      this.el.dataset.theme = next
      this.el.classList.toggle('is-day', next === 'day')
      this.el.classList.toggle('is-night', next === 'night')
    }
    if (changed) {
      for (const it of this.items) it.dirty = true
      if (notify) this.onChange?.()
    }
  }
  add({ id, html = '', anchor, priority = 0, cls = '', onClick, avoid = [] }) {
    const wrap = document.createElement('div'); wrap.className = 't3-label ' + cls
    wrap.innerHTML = `<div class="t3-label-box"></div><div class="t3-label-stem"></div>`
    if (onClick) { wrap.classList.add('clickable'); wrap.addEventListener('click', e => { e.stopPropagation(); onClick() }) }
    this.el.appendChild(wrap)
    const it = { id, wrap, box: wrap.firstChild, stem: wrap.lastChild, anchor, priority, w: 0, h: 0, dirty: true, hidden: false, html: null, avoid }
    if (cls.includes('t3-lb-unit')) {
      for (const [event, active] of [['pointerenter', true], ['pointerleave', false]]) wrap.addEventListener(event, () => {
        it.hovered = active; this.setClass(it, 'is-hovered', active); this.onChange()
      })
    }
    this.setHtml(it, html)
    this.items.push(it); return it
  }
  remove(it) { it.wrap.remove(); this.items = this.items.filter(x => x !== it) }
  clear() { this.items.forEach(it => it.wrap.remove()); this.items = [] }
  setHtml(it, html) { if (it.html !== html) { it.box.innerHTML = html; it.html = html; it.dirty = true } }
  update(camera, width, height, blockers = []) {
    if (!this.visible) { this.el.style.display = 'none'; return }
    this.el.style.display = ''
    const copilotBox = copilotSafeBlocker(this.el, width, height)
    const placed = copilotBox ? [...blockers, copilotBox] : blockers.slice()
    const protectedRects = [...new Set(this.items.flatMap(it => it.avoid))].map(box => _boxRect(box, camera, width, height)).filter(Boolean)
    const list = []
    for (const it of this.items) {
      if (it.hidden) { it.wrap.style.display = 'none'; continue }
      const p = typeof it.anchor === 'function' ? it.anchor() : it.anchor
      _v.copy(p).project(camera)
      if (_v.z > 1 || _v.z < -1 || Math.abs(_v.x) > 1.05 || Math.abs(_v.y) > 1.05) { it.wrap.style.display = 'none'; continue }
      it.wrap.style.display = ''
      if (it.dirty || !it.w) { it.w = it.box.offsetWidth; it.h = it.box.offsetHeight; it.dirty = false }
      list.push({ it, sx: (_v.x + 1) / 2 * width, sy: (1 - _v.y) / 2 * height, depth: _v.z })
    }
    list.sort((a, b) => ((b.it.priority + (b.it.boost || 0)) - (a.it.priority + (a.it.boost || 0))) || (a.depth - b.depth))
    const pad = 6, stemGap = 10
    for (const L of list) {
      const { it, sx, sy } = L
      // 八个方向逐圈搜索；标签矩形不得覆盖任何核心构筑物或已放置标签。
      const out = sx < width / 2 ? -1 : 1
      const directions = [[0, -1], [out, -1], [-out, -1], [out, 0], [-out, 0], [out, 1], [-out, 1], [0, 1]]
      let best = null
      for (let ring = 0; ring < 12 && !best; ring++) {
        const gap = stemGap + ring * Math.max(24, it.h + pad)
        for (const [dx, dy] of directions) {
          const r = { x: Math.round(sx - it.w / 2 + dx * (it.w / 2 + gap)), y: Math.round(sy - it.h / 2 + dy * (it.h / 2 + gap)), w: it.w, h: it.h }
          if (r.x < 2 || r.x + r.w > width - 2 || r.y < 2 || r.y + r.h > height - 2) continue
          const overlaps = q => r.x < q.x + q.w + pad && r.x + r.w + pad > q.x && r.y < q.y + q.h + pad && r.y + r.h + pad > q.y
          if (placed.some(overlaps) || protectedRects.some(overlaps)) continue
          best = r
          break
        }
      }
      if (!best) { it.wrap.style.display = 'none'; continue }
      placed.push(best)
      const x = Math.max(best.x, Math.min(best.x + it.w, sx)), y = Math.max(best.y, Math.min(best.y + it.h, sy))
      it.wrap.style.transform = `translate(${best.x}px, ${best.y}px)`
      it.stem.style.height = Math.hypot(sx - x, sy - y) + 'px'
      it.stem.style.left = (x - best.x) + 'px'; it.stem.style.top = (y - best.y) + 'px'
      it.stem.style.transform = `rotate(${Math.atan2(sy - y, sx - x) - Math.PI / 2}rad)`
    }
  }
  // 切换 class（如远景紧凑态/悬停展开），尺寸随之变化需重新测量
  setClass(it, cls, on) {
    if (it.wrap.classList.contains(cls) === !!on) return
    it.wrap.classList.toggle(cls, !!on); it.dirty = true
  }
  dispose() {
    if (this.disposed) return
    this.disposed = true
    if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function' && this._onTheme) {
      window.removeEventListener(THEME_EVENT, this._onTheme)
    }
    this._onTheme = null
    this.clear()
    this.el?.remove?.()
  }
}
