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
    list.sort((a, b) => ((b.it.priority + (b.it.boost || 0)) - (a.it.priority + (a.it.boost || 0))) || (a.depth - b.depth))
    const pad = 4, STEM0 = 10, LEVELS = 4
    for (const L of list) {
      const { it, sx, sy } = L
      // 候选位置：短引线优先，其次左右错开（锚点始终落在铭牌宽度内，引线保持竖直），最后才逐层抬高；
      // 错开方向优先朝屏幕外侧，形成左右交错而不是一路向上叠
      const out = sx < width / 2 ? -1 : 1, maxDx = Math.max(0, it.w / 2 - 10)
      const dxs = [0, out * 0.5 * maxDx, -out * 0.5 * maxDx, out * maxDx, -out * maxDx]
      let best = null
      for (let lv = 0; lv < LEVELS && !best; lv++) {
        const stem = STEM0 + lv * (it.h + pad)
        const y = sy - stem - it.h
        if (y < 2) break
        for (const dx of dxs) {
          const r = { x: sx - it.w / 2 + dx, y, w: it.w, h: it.h }
          if (r.x < 2 || r.x + r.w > width - 2) continue
          if (!placed.some(q => r.x < q.x + q.w + pad && r.x + r.w + pad > q.x && r.y < q.y + q.h + pad && r.y + r.h + pad > q.y)) { best = { r, stem, dx }; break }
        }
      }
      if (!best) {
        if (it.priority + (it.boost || 0) < 10) { it.wrap.style.display = 'none'; continue }
        const stem = STEM0; best = { r: { x: sx - it.w / 2, y: sy - stem - it.h, w: it.w, h: it.h }, stem, dx: 0 }
      }
      placed.push(best.r)
      it.wrap.style.transform = `translate(${Math.round(best.r.x)}px, ${Math.round(best.r.y)}px)`
      it.stem.style.height = best.stem + 'px'; it.stem.style.left = Math.round(it.w / 2 - best.dx) + 'px'
    }
  }
  // 切换 class（如远景紧凑态/悬停展开），尺寸随之变化需重新测量
  setClass(it, cls, on) {
    if (it.wrap.classList.contains(cls) === !!on) return
    it.wrap.classList.toggle(cls, !!on); it.dirty = true
  }
}
