const EDGE_GAP = 14
const MIN_CENTER = 280
const BLOCKER_SELECTOR = [
  '.hud-col.l', '.hud-col.r', '.hud-col-toggle', '.hud-kpis', '.hud-top', '.topbar',
  '.tw-cols-shell > *', '.maplibregl-ctrl-bottom-right', '.m3d-ctl', '.hud-copilot-bar',
  '.pm-dock > *', '.ck-ov-dock > *', '.storm-sim-bar', '[data-map-blocker]',
].join(',')
const CONTROL_SELECTOR = '.maplibregl-ctrl-bottom-right,.m3d-ctl'

function rectOf(rect) {
  if (!rect) return null
  const left = Number(rect.left ?? rect.x), top = Number(rect.top ?? rect.y)
  const width = Number(rect.width ?? (rect.right - left)), height = Number(rect.height ?? (rect.bottom - top))
  if (![left, top, width, height].every(Number.isFinite) || width < 0 || height < 0) return null
  return { left, top, right: left + width, bottom: top + height, width, height }
}

const clamp = (value, min, max) => Math.max(min, Math.min(max, value))
const overlap = (a, b) => Math.max(0, Math.min(a.right, b.right) - Math.max(a.left, b.left)) * Math.max(0, Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top))
const pointOf = point => Array.isArray(point) ? { x: Number(point[0]), y: Number(point[1]) } : { x: Number(point?.x), y: Number(point?.y) }
const documentOf = element => element?.ownerDocument || (typeof document === 'undefined' ? null : document)

function visible(el) {
  if (!el?.getBoundingClientRect) return false
  const view = documentOf(el)?.defaultView
  for (let node = el; node?.nodeType === 1; node = node.parentElement) {
    const style = view?.getComputedStyle?.(node)
    if (node.hidden || (style && (style.display === 'none' || style.visibility === 'hidden' || style.visibility === 'collapse' || style.opacity === '0'))) return false
  }
  const r = el.getBoundingClientRect()
  return r.width > 0 && r.height > 0
}

function containerMetrics(containerEl) {
  const rect = rectOf(containerEl?.getBoundingClientRect?.())
  if (!rect?.width || !rect.height) return null
  const width = Number(containerEl.clientWidth || containerEl.offsetWidth || rect.width)
  const height = Number(containerEl.clientHeight || containerEl.offsetHeight || rect.height)
  return { rect, width, height, sx: rect.width / width, sy: rect.height / height }
}

function measuredBlockers(containerEl, metrics = containerMetrics(containerEl)) {
  const doc = documentOf(containerEl)
  if (!metrics || !doc) return []
  const { rect, sx, sy, width, height } = metrics
  return [...doc.querySelectorAll(BLOCKER_SELECTOR)].filter(visible).flatMap(el => {
    // The shell is transparent and covers the whole map; measure its actual columns instead.
    if (el.matches('.tw-cols-shell > *') && el.querySelector?.('.hud-col')) return []
    const screen = rectOf(el.getBoundingClientRect())
    if (!screen || !overlap(rect, screen)) return []
    const local = rectOf({
      left: Math.max(0, (screen.left - rect.left) / sx), top: Math.max(0, (screen.top - rect.top) / sy),
      right: Math.min(width, (screen.right - rect.left) / sx), bottom: Math.min(height, (screen.bottom - rect.top) / sy),
    })
    return local ? [{ el, local, control: el.matches(CONTROL_SELECTOR) }] : []
  })
}

function capPair(a, b, dimension) {
  const budget = Math.max(0, dimension - Math.min(MIN_CENTER, dimension))
  const ratio = a + b > budget ? budget / (a + b) : 1
  return [Math.floor(a * ratio), Math.floor(b * ratio)]
}

// DOMRects are physical viewport pixels; MapLibre padding is in the unscaled map's CSS pixels.
export function measureMapSafePadding(containerEl) {
  const metrics = containerMetrics(containerEl)
  if (!metrics) return { top: 0, right: 0, bottom: 0, left: 0 }
  const { width, height } = metrics
  const pad = { top: EDGE_GAP, right: EDGE_GAP, bottom: EDGE_GAP, left: EDGE_GAP }
  for (const { el, local: r, control } of measuredBlockers(containerEl, metrics)) {
    const topBar = el.matches('.hud-kpis,.hud-top,.topbar')
    const bottomBar = el.matches('.hud-copilot-bar,.pm-dock > *,.ck-ov-dock > *,.storm-sim-bar')
    const sidePanel = el.matches('.hud-col.l,.hud-col.r,.hud-col-toggle')
    const side = !topBar && !bottomBar && !control && (sidePanel || r.width < width * 0.5)
    if (side && (el.matches('.hud-col.l,.hud-col-toggle.l') || r.left <= 24)) pad.left = Math.max(pad.left, r.right + EDGE_GAP)
    if (side && (el.matches('.hud-col.r,.hud-col-toggle.r') || r.right >= width - 24)) pad.right = Math.max(pad.right, width - r.left + EDGE_GAP)
    if (topBar || (!side && !control && r.top <= 24 && r.height < height * 0.45)) pad.top = Math.max(pad.top, r.bottom + EDGE_GAP)
    if ((bottomBar || control || !side) && r.top >= height * 0.5 && r.bottom >= height - Math.max(100, height * 0.2)) pad.bottom = Math.max(pad.bottom, height - r.top + EDGE_GAP)
  }
  ;[pad.left, pad.right] = capPair(pad.left, pad.right, width)
  ;[pad.top, pad.bottom] = capPair(pad.top, pad.bottom, height)
  return pad
}

function resultRect(left, top, width, height) {
  return { left, top, x: left, y: top, right: left + width, bottom: top + height, width, height, hidden: width <= 0 || height <= 0 }
}

// Coordinates share the caller's coordinate system. When no full-size slot exists, return
// the largest available card size as width/height so the caller can scroll its content.
export function computeSafeFloatingPos(anchorPoint, cardSize, boundsRect, blockers = []) {
  const anchor = pointOf(anchorPoint), bounds = rectOf(boundsRect)
  const width = Math.max(0, Number(cardSize?.width) || 0), height = Math.max(0, Number(cardSize?.height) || 0)
  if (!bounds || !Number.isFinite(anchor.x) || !Number.isFinite(anchor.y)) return resultRect(0, 0, 0, 0)
  const occupied = blockers.map(item => rectOf(item?.rect || item)).filter(r => r && r.width && r.height && overlap(r, bounds))
  const distance = rect => Math.hypot(rect.left + rect.width / 2 - anchor.x, rect.top + rect.height / 2 - anchor.y)
  const xs = new Set([bounds.left, bounds.right - width, anchor.x - width / 2])
  const ys = new Set([bounds.top, bounds.bottom - height, anchor.y - height - EDGE_GAP, anchor.y + EDGE_GAP])
  occupied.forEach(r => { xs.add(r.left - width - EDGE_GAP); xs.add(r.right + EDGE_GAP); ys.add(r.top - height - EDGE_GAP); ys.add(r.bottom + EDGE_GAP) })
  let best = null
  if (width <= bounds.width && height <= bounds.height) {
    for (const x of xs) for (const y of ys) {
      const rect = resultRect(clamp(x, bounds.left, bounds.right - width), clamp(y, bounds.top, bounds.bottom - height), width, height)
      if (!occupied.some(r => overlap(rect, r)) && (!best || distance(rect) < distance(best))) best = rect
    }
  }
  if (best) return best
  // Scan horizontal strips bounded by obstacle edges; merge occupied vertical intervals.
  const edges = [...new Set([bounds.left, bounds.right, ...occupied.flatMap(r => [clamp(r.left, bounds.left, bounds.right), clamp(r.right, bounds.left, bounds.right)])])].sort((a, b) => a - b)
  let bestArea = 0
  for (let i = 0; i < edges.length - 1; i++) for (let j = i + 1; j < edges.length; j++) {
    const left = edges[i], right = edges[j]
    const intervals = occupied.filter(r => r.left < right && r.right > left).map(r => [Math.max(bounds.top, r.top), Math.min(bounds.bottom, r.bottom)]).sort((a, b) => a[0] - b[0])
    const gaps = []
    let cursor = bounds.top
    for (const [start, end] of intervals) {
      if (start > cursor) gaps.push([cursor, start])
      cursor = Math.max(cursor, end)
    }
    if (cursor < bounds.bottom) gaps.push([cursor, bounds.bottom])
    for (const [top, bottom] of gaps) {
      const w = Math.min(width, right - left), h = Math.min(height, bottom - top)
      const candidate = resultRect(clamp(anchor.x - w / 2, left, right - w), clamp(anchor.y - h / 2, top, bottom - h), w, h)
      const area = w * h
      if (area > bestArea || (area > 0 && area === bestArea && distance(candidate) < distance(best))) { best = candidate; bestArea = area }
    }
  }
  return best || resultRect(bounds.left, bounds.top, 0, 0)
}

function viewportBounds(containerEl, metrics) {
  const { rect, width, height, sx, sy } = metrics
  const doc = documentOf(containerEl), view = doc?.defaultView
  const viewportWidth = doc?.documentElement?.clientWidth || view?.innerWidth || rect.right
  const viewportHeight = doc?.documentElement?.clientHeight || view?.innerHeight || rect.bottom
  return rectOf({
    left: Math.max(EDGE_GAP, -rect.left / sx + EDGE_GAP), top: Math.max(EDGE_GAP, -rect.top / sy + EDGE_GAP),
    right: Math.min(width - EDGE_GAP, (viewportWidth - rect.left) / sx - EDGE_GAP), bottom: Math.min(height - EDGE_GAP, (viewportHeight - rect.top) / sy - EDGE_GAP),
  })
}

function popupGeometry(map, lngLat, containerEl, size) {
  const metrics = containerMetrics(containerEl)
  if (!metrics) return null
  const bounds = viewportBounds(containerEl, metrics), point = map.project(lngLat)
  if (!bounds) return null
  const blockers = measuredBlockers(containerEl, metrics).map(({ local: r }) => rectOf({ left: r.left - 8, top: r.top - 8, right: r.right + 8, bottom: r.bottom + 8 }))
  return computeSafeFloatingPos(point, size, bounds, blockers)
}

function popupElementGeometry(element, containerEl, metrics, size) {
  const bounds = viewportBounds(containerEl, metrics)
  if (!bounds) return null
  const rect = element.getBoundingClientRect(), { sx, sy, rect: mapRect } = metrics
  const point = { x: (rect.left - mapRect.left) / sx + size.width / 2, y: (rect.top - mapRect.top) / sy + size.height / 2 }
  const blockers = measuredBlockers(containerEl, metrics).map(({ local: r }) => rectOf({ left: r.left - 8, top: r.top - 8, right: r.right + 8, bottom: r.bottom + 8 }))
  return computeSafeFloatingPos(point, size, bounds, blockers)
}

// Omitting anchor lets MapLibre perform its native automatic edge selection first.
export function safePopupPlacement(map, lngLat, containerEl, { width = 340, height = 220, offset = 14 } = {}) {
  const point = map?.project?.(lngLat)
  const pos = point && popupGeometry(map, lngLat, containerEl, { width, height })
  if (!pos || pos.hidden) return { offset }
  const anchor = pos.bottom <= point.y ? 'bottom' : pos.top >= point.y ? 'top' : pos.right <= point.x ? 'right' : pos.left >= point.x ? 'left' : undefined
  return { anchor, offset }
}

export function ensureLngLatInSafeZone(map, lngLat, containerEl = map?.getContainer?.(), options = {}) {
  const metrics = containerMetrics(containerEl)
  if (!map?.project || !map?.easeTo || !metrics || !lngLat) return false
  const p = map.project(lngLat), padding = measureMapSafePadding(containerEl)
  const marginX = Math.max(20, Number(options.width || 0) / 2), marginY = Math.max(20, Number(options.height || 0) / 2)
  const left = padding.left + marginX, right = metrics.width - padding.right - marginX
  const top = padding.top + marginY, bottom = metrics.height - padding.bottom - marginY
  if (p.x >= left && p.x <= right && p.y >= top && p.y <= bottom) return false
  map.easeTo({ center: lngLat, padding, retainPadding: false, duration: options.duration ?? 420 })
  return true
}

export function panPopupIntoSafeView(map, lngLat, popupEl, containerEl = map?.getContainer?.()) {
  const element = popupEl?.getElement?.() || popupEl
  const metrics = containerMetrics(containerEl)
  if (!element?.getBoundingClientRect || !metrics) return false
  const rect = element.getBoundingClientRect()
  return ensureLngLatInSafeZone(map, lngLat, containerEl, { width: rect.width / metrics.sx, height: rect.height / metrics.sy })
}

function observeLayout(map, containerEl, update, { onMove = true } = {}) {
  const doc = documentOf(containerEl), view = doc?.defaultView
  let frame = 0, stopped = false
  const schedule = () => { if (!frame && !stopped) frame = view.requestAnimationFrame(() => { frame = 0; update() }) }
  if (onMove) map.on('move', update)
  map.on('resize', schedule)
  view?.addEventListener('resize', schedule); view?.addEventListener('scroll', schedule, true)
  const ro = view?.ResizeObserver ? new view.ResizeObserver(schedule) : null
  ro?.observe(containerEl)
  const mo = view?.MutationObserver ? new view.MutationObserver(records => {
    if (records.some(record => !record.target.closest?.('.m3d-wrap'))) schedule()
  }) : null
  doc?.querySelectorAll('.hud-stage-fg,.hud-cols,.tw-cols-shell,.hud-col,.hud-kpis,.hud-top,.hud-copilot-bar,.topbar,.pm-dock,.ck-ov-dock,.storm-sim-bar').forEach(el => {
    ro?.observe(el)
    mo?.observe(el, { attributes: true, childList: true, subtree: true, attributeFilter: ['class', 'style', 'hidden'] })
  })
  const screen = containerEl.closest?.('.screen-fit')
  if (screen) mo?.observe(screen, { attributes: true, attributeFilter: ['style', 'class'] })
  return () => {
    stopped = true; if (frame) view.cancelAnimationFrame(frame)
    if (onMove) map.off('move', update)
    map.off('resize', schedule)
    view?.removeEventListener('resize', schedule); view?.removeEventListener('scroll', schedule, true)
    ro?.disconnect(); mo?.disconnect()
  }
}

const popupLayers = new WeakMap()

function popupLayerFor(map, containerEl) {
  const doc = documentOf(containerEl)
  if (!map || !doc?.body) return null
  let record = popupLayers.get(map)
  if (!record) {
    const layer = doc.createElement('div')
    layer.className = 'm3d-popup-layer'
    layer.style.transformOrigin = '0 0'
    doc.body.appendChild(layer)
    const entries = new Map()
    const view = doc.defaultView
    const sync = () => {
      const metrics = containerMetrics(containerEl)
      if (!metrics) { layer.style.visibility = 'hidden'; return }
      const { rect, width, height, sx, sy } = metrics
      Object.assign(layer.style, { visibility: 'visible', left: rect.left + 'px', top: rect.top + 'px', width: width + 'px', height: height + 'px', transform: 'scale(' + sx + ',' + sy + ')' })
      for (const { popup: current, element: el } of entries.values()) {
        const bounds = viewportBounds(containerEl, metrics)
        if (!bounds) { el.style.visibility = 'hidden'; continue }
        const content = el.querySelector('.maplibregl-popup-content')
        const setLimits = (maxWidth, maxHeight) => {
          el.style.setProperty('--m3d-popup-max-width', maxWidth + 'px')
          el.style.setProperty('--m3d-popup-max-height', maxHeight + 'px')
          content?.style.setProperty('max-width', maxWidth + 'px', 'important')
          content?.style.setProperty('max-height', maxHeight + 'px', 'important')
        }
        setLimits(Math.min(340, bounds.width), Math.min(560, bounds.height))
        el.style.translate = 'none'
        let measured = el.getBoundingClientRect()
        let pos = null
        for (let attempt = 0; attempt < 3; attempt++) {
          const size = { width: measured.width / sx, height: measured.height / sy }
          pos = current ? popupGeometry(map, current.getLngLat(), containerEl, size) : popupElementGeometry(el, containerEl, metrics, size)
          if (!pos || pos.hidden) break
          if (pos.width + 0.5 >= measured.width / sx && pos.height + 0.5 >= measured.height / sy) break
          setLimits(Math.min(pos.width, measured.width / sx), Math.min(pos.height, measured.height / sy))
          measured = el.getBoundingClientRect()
        }
        if (pos && !pos.hidden) {
          const size = { width: measured.width / sx, height: measured.height / sy }
          pos = current ? popupGeometry(map, current.getLngLat(), containerEl, size) : popupElementGeometry(el, containerEl, metrics, size)
        }
        if (!pos || pos.hidden) { el.style.visibility = 'hidden'; continue }
        el.style.visibility = 'visible'
        if (pos && !pos.hidden) {
          const dx = pos.left - (measured.left - rect.left) / sx, dy = pos.top - (measured.top - rect.top) / sy
          el.classList.toggle('m3d-popup-detached', Math.hypot(dx, dy) > 24)
          el.style.translate = dx + 'px ' + dy + 'px'
        }
      }
    }
    const stop = observeLayout(map, containerEl, sync)
    let disposed = false, layerObserver
    const dispose = () => {
      if (disposed) return
      disposed = true; stop(); layerObserver?.disconnect(); layer.remove(); popupLayers.delete(map); map.off('remove', dispose)
    }
    layerObserver = view?.MutationObserver ? new view.MutationObserver(records => {
      const removed = records.flatMap(record => [...record.removedNodes]).filter(node => node.nodeType === 1)
      for (const entry of [...entries.values()]) {
        if (removed.some(node => node === entry.element || node.contains?.(entry.element)) && !layer.contains(entry.element)) entry.detach()
      }
    }) : null
    layerObserver?.observe(layer, { childList: true })
    map.on('remove', dispose)
    record = { layer, entries, sync, dispose }
    popupLayers.set(map, record)
  }
  return record
}

function registerPopupElement(record, popup, element) {
  let entry = [...record.entries.values()].find(item => item.element === element)
  if (entry) {
    if (popup && !entry.popup) { entry.popup = popup; popup.on('close', entry.detach) }
    return entry.detach
  }
  const key = popup || element
  let detached = false
  entry = { popup, element, detach: null }
  entry.detach = () => {
    if (detached) return
    detached = true
    popup?.off('close', entry.detach); record.entries.delete(key)
    if (!record.entries.size) record.dispose()
  }
  record.entries.set(key, entry)
  popup?.on('close', entry.detach)
  return entry.detach
}

// A body-level portal escapes .hud-stage-bg's lower stacking context and mirrors ScreenFit.
export function attachPopupToSafeLayer(map, popup, containerEl = map?.getContainer?.()) {
  const element = popup?.getElement?.(), record = popupLayerFor(map, containerEl)
  if (!record || !element) return () => {}
  const detach = registerPopupElement(record, popup, element)
  if (element.parentNode !== record.layer) record.layer.appendChild(element)
  record.sync()
  return detach
}

export function attachPopupElementToSafeLayer(map, element, containerEl = map?.getContainer?.()) {
  const record = popupLayerFor(map, containerEl)
  if (!record || !element) return () => {}
  const detach = registerPopupElement(record, null, element)
  if (element.parentNode !== record.layer) record.layer.appendChild(element)
  record.sync()
  return detach
}

// Place navigation and 2D/3D controls as one block, excluding the controls themselves
// from obstacle measurements so repeated layout updates cannot accumulate padding.
export function observeMapSafeControls(map, containerEl = map?.getContainer?.()) {
  const nav = containerEl?.querySelector?.('.maplibregl-ctrl-bottom-right')
  const toggle = containerEl?.parentElement?.querySelector?.('.m3d-ctl')
  if (!nav) return () => {}
  const previous = [nav, toggle].filter(Boolean).map(el => [el, el.getAttribute('style')])
  const update = () => {
    const metrics = containerMetrics(containerEl)
    if (!metrics) return
    const bounds = viewportBounds(containerEl, metrics)
    if (!bounds) return
    const width = Math.max(nav.offsetWidth || 46, toggle?.offsetWidth || 0)
    const navHeight = nav.offsetHeight || 102, toggleHeight = toggle?.offsetHeight || 0
    const height = navHeight + (toggleHeight ? toggleHeight + 12 : 0)
    const blockers = measuredBlockers(containerEl, metrics).filter(item => !item.control).map(item => item.local)
    const pos = computeSafeFloatingPos([bounds.right - width / 2, bounds.bottom - height / 2], { width, height }, bounds, blockers)
    const fits = !pos.hidden && pos.width >= width && pos.height >= height
    for (const [el, top] of [[nav, pos.top + (toggleHeight ? toggleHeight + 12 : 0)], [toggle, pos.top]]) {
      if (!el) continue
      const styles = { left: pos.left + 'px', top: top + 'px', right: 'auto', bottom: 'auto', visibility: fits ? 'visible' : 'hidden' }
      for (const [key, value] of Object.entries(styles)) if (el.style.getPropertyValue(key) !== value) el.style.setProperty(key, value, 'important')
    }
  }
  const stop = observeLayout(map, containerEl, update, { onMove: false })
  const doc = documentOf(containerEl), view = doc?.defaultView
  const popups = view?.MutationObserver ? new view.MutationObserver(records => {
    for (const node of records.flatMap(record => [...record.addedNodes])) {
      if (node.nodeType !== 1) continue
      const candidates = [node, ...node.querySelectorAll?.('.maplibregl-popup.m3d-tt') || []]
      for (const popup of candidates) if (popup.matches?.('.maplibregl-popup.m3d-tt') && containerEl.contains(popup)) attachPopupElementToSafeLayer(map, popup, containerEl)
    }
  }) : null
  popups?.observe(containerEl, { childList: true, subtree: true })
  update()
  return () => { popups?.disconnect(); stop(); previous.forEach(([el, style]) => { if (style == null) el.removeAttribute('style'); else el.setAttribute('style', style) }) }
}
