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
export class LabelLayer {
  constructor(onChange = () => {}) { this.el = document.createElement('div'); this.el.className = 't3-labels'; this.items = []; this.visible = true; this.onChange = onChange }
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
    const placed = blockers.slice()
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
}
