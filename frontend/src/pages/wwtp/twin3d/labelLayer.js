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
  background:linear-gradient(180deg,rgba(14,84,148,.96),rgba(56,189,248,.78));
  box-shadow:0 0 3px rgba(255,255,255,.55);
}
.t3-labels.is-day .t3-label .t3-label-stem::after{
  background:#38bdf8;
  border:1.5px solid #ffffff;
  box-shadow:0 0 0 1px rgba(12,52,98,.75),0 1px 5px rgba(8,24,52,.42);
}
.t3-labels.is-day .t3-label.is-hovered,
.t3-labels.is-day .t3-label.is-sel{z-index:20;}
.t3-labels.is-day .t3-label.is-hovered .t3-label-stem,
.t3-labels.is-day .t3-label.is-sel .t3-label-stem{
  background:linear-gradient(180deg,#e0f7ff,#38bdf8);
  box-shadow:0 0 6px rgba(56,189,248,.7);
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
.t3-labels.is-day .t3-label.t3-lb-aux .t3-label-stem{background:rgba(14,84,148,.82);}
.t3-labels.is-day .t3-label.t3-lb-eq .t3-label-box{
  background:rgba(10,31,64,.90);
  color:#f0f8ff;
  border-color:rgba(147,213,255,.62);
}
.t3-labels.is-day .t3-label.is-sel .t3-label-box,
.t3-labels.is-day .t3-label.is-hovered .t3-label-box,
.t3-labels.is-day .t3-label.t3-lb-eq.is-hovered .t3-label-box,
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

function ccw(ax, ay, bx, by, cx, cy) {
  return (cy - ay) * (bx - ax) > (by - ay) * (cx - ax)
}

function segmentsCross(ax, ay, bx, by, cx, cy, dx, dy) {
  if (Math.hypot(ax - cx, ay - cy) < 2) return false
  if (Math.max(ax, bx) < Math.min(cx, dx) || Math.max(cx, dx) < Math.min(ax, bx)) return false
  if (Math.max(ay, by) < Math.min(cy, dy) || Math.max(cy, dy) < Math.min(ay, by)) return false
  return ccw(ax, ay, cx, cy, dx, dy) !== ccw(bx, by, cx, cy, dx, dy) &&
    ccw(ax, ay, bx, by, cx, cy) !== ccw(ax, ay, bx, by, dx, dy)
}

function buildNearCandidates(sx, sy, w, h, maxStem) {
  const out = []
  const vertGaps = [8, 16, 26, 36, 48, 62]
  const topOffsets = [0, -22, 22, -44, 44, -66, 66]
  const wideOffset = Math.min(96, Math.round(w * 0.45))
  if (wideOffset > 66) topOffsets.push(-wideOffset, wideOffset)
  for (const gap of vertGaps) {
    if (gap > maxStem + 6) break
    for (const dx of topOffsets) {
      out.push({
        x: Math.round(sx - w / 2 + dx),
        y: Math.round(sy - gap - h),
        w,
        h,
        dirPenalty: dx === 0 ? 0 : 4 + Math.abs(dx) * 0.12,
      })
    }
  }
  const sideGaps = [8, 18, 30, 44]
  const sideDy = [0, -16, 16, -32, 32]
  for (const gap of sideGaps) {
    if (gap > maxStem + 6) break
    for (const dy of sideDy) {
      out.push({ x: Math.round(sx + gap), y: Math.round(sy - h / 2 + dy), w, h, dirPenalty: 12 + Math.abs(dy) * 0.12 })
      out.push({ x: Math.round(sx - w - gap), y: Math.round(sy - h / 2 + dy), w, h, dirPenalty: 12 + Math.abs(dy) * 0.12 })
    }
  }
  for (const gap of [8, 18, 30, 44]) {
    if (gap > maxStem + 6) break
    for (const dx of [0, -24, 24, -48, 48]) {
      out.push({ x: Math.round(sx - w / 2 + dx), y: Math.round(sy + gap), w, h, dirPenalty: 18 + Math.abs(dx) * 0.12 })
    }
  }
  return out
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
  add({ id, html = '', anchor, priority = 0, cls = '', onClick, onHover, avoid = [], maxStem = null, keepClose = false }) {
    const wrap = document.createElement('div'); wrap.className = 't3-label ' + cls
    wrap.style.display = 'none'
    wrap.innerHTML = `<div class="t3-label-box"></div><div class="t3-label-stem"></div>`
    if (onClick) { wrap.classList.add('clickable'); wrap.addEventListener('click', e => { e.stopPropagation(); onClick() }) }
    this.el.appendChild(wrap)
    const it = { id, wrap, box: wrap.firstChild, stem: wrap.lastChild, anchor, priority, cls, w: 0, h: 0, dirty: true, hidden: false, html: null, avoid, maxStem, keepClose }
    if (onHover || cls.includes('t3-lb-unit') || cls.includes('t3-lb-eq')) {
      for (const [event, active] of [['pointerenter', true], ['pointerleave', false]]) wrap.addEventListener(event, () => {
        it.hovered = active; this.setClass(it, 'is-hovered', active); onHover?.(active); this.onChange()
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
    const list = []
    for (const it of this.items) {
      if (it.hidden) { it.wrap.style.display = 'none'; continue }
      const p = typeof it.anchor === 'function' ? it.anchor() : it.anchor
      _v.copy(p).project(camera)
      if (_v.z > 1 || _v.z < -1 || Math.abs(_v.x) > 1.05 || Math.abs(_v.y) > 1.05) { it.wrap.style.display = 'none'; continue }
      it.wrap.style.display = ''
      if (it.dirty || !it.w) {
        it.w = Math.ceil(it.box.offsetWidth)
        it.h = Math.ceil(it.box.offsetHeight)
        if (it.w > 0 && it.h > 0) it.dirty = false
      }
      list.push({ it, sx: (_v.x + 1) / 2 * width, sy: (1 - _v.y) / 2 * height, depth: _v.z })
    }
    list.sort((a, b) => ((b.it.priority + (b.it.boost || 0)) - (a.it.priority + (a.it.boost || 0))) || (a.depth - b.depth))
    const pad = 4
    const placedLeaders = []
    const overlapsAny = (r, rects) => rects.some(q => r.x < q.x + q.w + pad && r.x + r.w + pad > q.x && r.y < q.y + q.h + pad && r.y + r.h + pad > q.y)
    for (const L of list) {
      const { it, sx, sy } = L
      const isEquip = it.keepClose || it.cls.includes('t3-lb-eq')
      const focused = it.hovered || it.wrap.classList.contains('is-hovered') || it.wrap.classList.contains('is-sel') || it.wrap.classList.contains('is-patrol') || it.wrap.classList.contains('is-alarm')
      const baseMax = Number.isFinite(it.maxStem) ? it.maxStem : (isEquip ? 52 : 68)
      const maxStem = focused ? Math.max(baseMax, isEquip ? 76 : 96) : (it.priority >= 10 ? Math.max(baseMax, 92) : baseMax)
      const localAvoid = !isEquip && it.avoid?.length
        ? it.avoid.map(box => _boxRect(box, camera, width, height)).filter(rect => rect && rect.w < 180 && rect.h < 180)
        : []
      const candidates = buildNearCandidates(sx, sy, it.w, it.h, maxStem)
      let best = null, bestCost = Infinity
      for (const cand of candidates) {
        if (cand.x < 2 || cand.x + it.w > width - 2 || cand.y < 2 || cand.y + it.h > height - 2) continue
        if (overlapsAny(cand, placed)) continue
        const x = Math.max(cand.x, Math.min(cand.x + it.w, sx))
        const y = Math.max(cand.y, Math.min(cand.y + it.h, sy))
        const dist = Math.hypot(sx - x, sy - y)
        if (dist > maxStem) continue
        let crossings = 0
        for (const lead of placedLeaders) {
          if (segmentsCross(sx, sy, x, y, lead.sx, lead.sy, lead.x, lead.y)) crossings++
        }
        let anchorHits = 0
        for (const other of list) {
          if (other.it === it) continue
          if (other.sx >= cand.x - 6 && other.sx <= cand.x + it.w + 6 && other.sy >= cand.y - 6 && other.sy <= cand.y + it.h + 6) anchorHits++
        }
        const avoidPenalty = localAvoid.length && overlapsAny(cand, localAvoid) ? 90 : 0
        const cost = dist + cand.dirPenalty + crossings * 260 + anchorHits * 160 + avoidPenalty
        if (cost < bestCost) {
          bestCost = cost
          best = { x: cand.x, y: cand.y, w: it.w, h: it.h, ax: x, ay: y, dist }
        }
      }
      if (!best) { it.wrap.style.display = 'none'; continue }
      placed.push({ x: best.x, y: best.y, w: best.w, h: best.h })
      placedLeaders.push({ sx, sy, x: best.ax, y: best.ay })
      it.wrap.style.transform = `translate(${best.x}px, ${best.y}px)`
      it.stem.style.height = Math.round(best.dist * 10) / 10 + 'px'
      it.stem.style.left = (best.ax - best.x) + 'px'; it.stem.style.top = (best.ay - best.y) + 'px'
      it.stem.style.transform = `rotate(${Math.atan2(sy - best.ay, sx - best.ax) - Math.PI / 2}rad)`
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
