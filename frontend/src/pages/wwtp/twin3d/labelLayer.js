// 三维 HTML 标签层：每帧投影 + 贪心避让（上移错层 + 引线）、避开舞台上的浮动面板（blockers），支持 CSS 缩放容器（ScreenFit）
import * as THREE from 'three'
const _v = new THREE.Vector3()
export class LabelLayer {
  constructor() { this.el = document.createElement('div'); this.el.className = 't3-labels'; this.items = []; this.visible = true }
  add({ id, html = '', anchor, priority = 0, cls = '', onClick }) {
    const wrap = document.createElement('div'); wrap.className = 't3-label ' + cls
    wrap.innerHTML = `<div class="t3-label-box"></div><div class="t3-label-stem"></div>`
    if (onClick) { wrap.classList.add('clickable'); wrap.addEventListener('click', e => { e.stopPropagation(); onClick() }) }
    this.el.appendChild(wrap)
    const it = { id, wrap, box: wrap.firstChild, stem: wrap.lastChild, anchor, priority, w: 0, h: 0, dirty: true, hidden: false, html: null }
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
    list.sort((a, b) => (b.it.priority - a.it.priority) || (a.depth - b.depth))
    const pad = 4
    for (const L of list) {
      const { it, sx, sy } = L; let ok = false, stem = 12, dx = 0
      for (let k = 0; k < 14 && !ok; k++) {
        for (const ox of [0, -0.55, 0.55]) {
          const x = sx - it.w / 2 + ox * it.w * (k > 3 ? 1 : 0)
          const r = { x, y: sy - stem - it.h, w: it.w, h: it.h }
          if (r.y < 2) break
          if (r.x < 2 || r.x + r.w > width - 2) continue
          if (!placed.some(q => r.x < q.x + q.w + pad && r.x + r.w + pad > q.x && r.y < q.y + q.h + pad && r.y + r.h + pad > q.y)) { placed.push(r); ok = true; dx = r.x - (sx - it.w / 2); break }
          if (k <= 3) break
        }
        if (!ok) stem += it.h * 0.6 + 4
      }
      if (!ok && it.priority < 10) { it.wrap.style.display = 'none'; continue }
      it.wrap.style.transform = `translate(${Math.round(sx - it.w / 2 + dx)}px, ${Math.round(sy - stem - it.h)}px)`
      it.stem.style.height = stem + 'px'; it.stem.style.left = Math.round(it.w / 2 - dx) + 'px'
    }
  }
}
