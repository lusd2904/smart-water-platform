export const TOUR_EVENT = 'sw:twin3d-tour'
let activeTour = null

export function prefersReducedMotion() {
  return typeof window !== 'undefined' && Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches)
}

// Host: { sceneId?, goTourStep(step), clearTourHighlight(), getStepTarget?(highlight) }.
// The host resolves camera.anchorKey to actual model coordinates, using the
// model-local camera.pos/target as a fallback, and owns camera flights/highlights.
export function resolveTourHost(engine, scene) {
  const candidates = [engine?.current ?? engine, typeof window !== 'undefined' ? window.__tw3dActiveTourHost : null]
  return candidates.find(host => host && !host.disposed && (!host.sceneId || host.sceneId === scene) &&
    typeof host.goTourStep === 'function' && typeof host.clearTourHighlight === 'function') || null
}

export function registerTourHost(host) {
  if (typeof window === 'undefined') return () => {}
  window.__tw3dActiveTourHost = host
  return () => { if (window.__tw3dActiveTourHost === host) delete window.__tw3dActiveTourHost }
}

export function findTourViewport(trigger) {
  if (typeof document === 'undefined') return null
  for (let element = trigger?.parentElement; element && element !== document.body; element = element.parentElement) {
    const canvas = element.querySelector('canvas')
    if (!canvas) continue
    const rect = canvas.getBoundingClientRect()
    if (rect.width > 40 && rect.height > 40 && !element.querySelector('.tw3-error,.has-error,[data-tour-unavailable]')) return element
  }
  return null
}

export function createLiveTour({ scene, engine, onUnavailable, onReplaced } = {}) {
  let host = null, started = false, stopped = false, live = false, index = 0, item = null, revision = 0
  const clear = () => { try { host?.clearTourHighlight() } catch { /* Scene may already be disposed. */ } }
  const prepare = step => {
    if (!step) return step
    const reducedMotion = prefersReducedMotion()
    return { ...step, reducedMotion, instant: reducedMotion, transitionDuration: reducedMotion ? 0 : .8,
      camera: { ...step.camera, duration: reducedMotion ? 0 : .8, instant: reducedMotion, animate: !reducedMotion } }
  }
  const emit = action => {
    const detail = { action, scene, stepIndex: index, step: item }
    if (typeof window === 'undefined') return detail
    // Event-only hosts may acknowledge with preventDefault() or detail.handled =
    // true, optionally providing detail.host. A canvas alone never means that
    // anything can actually move its camera or highlight real components.
    const event = new CustomEvent(TOUR_EVENT, { detail, cancelable: true })
    if (!window.dispatchEvent(event)) detail.handled = true
    return detail
  }
  const fail = () => {
    if (stopped) return
    clear()
    host = null
    live = false
    onUnavailable?.()
  }
  const drive = () => {
    if (!host) return
    const currentRevision = ++revision
    try {
      clear()
      const result = host.goTourStep(item)
      if (result?.then) Promise.resolve(result).catch(() => { if (!stopped && revision === currentRevision) fail() })
    } catch { fail() }
  }
  const tour = {
    get live() { return live },
    get host() { return host },
    start(stepIndex, step) {
      if (started || stopped) return live
      if (activeTour && activeTour !== tour) { const previous = activeTour; previous.stop(); previous.onReplaced?.() }
      activeTour = tour
      started = true
      index = stepIndex
      item = prepare(step)
      host = resolveTourHost(engine, scene)
      const detail = emit('start')
      host ||= resolveTourHost(detail.host, scene)
      live = Boolean(host || detail.handled)
      drive()
      return live
    },
    step(stepIndex, step) {
      if (!started || stopped) return
      index = stepIndex
      item = prepare(step)
      const nextHost = resolveTourHost(engine, scene)
      if (nextHost && nextHost !== host) { clear(); host = nextHost }
      emit('step')
      drive()
    },
    stop() {
      if (stopped || !started) return
      stopped = true
      revision++
      clear()
      emit('stop')
      if (activeTour === tour) activeTour = null
    },
    onReplaced,
  }
  return tour
}

// A portal's visible rectangle is mirrored inside the real renderer host, so
// TwinEngine's host-local data-blockers also keep projected labels off the bar.
export function watchTourDock(panel, viewport, engine) {
  if (!panel || typeof window === 'undefined') return () => {}
  const host = engine?.host || engine?.engine?.host || viewport?.querySelector('canvas')?.parentElement
  const scope = viewport || host?.parentElement
  const proxy = host ? document.createElement('div') : null
  if (proxy) { proxy.setAttribute('data-blockers', ''); host.appendChild(proxy) }
  let frame = null
  const place = () => {
    frame = null
    const rect = scope?.getBoundingClientRect()
    let left = Math.max(12, rect?.left || 0), right = Math.min(window.innerWidth - 12, rect?.right || window.innerWidth)
    const obstacles = scope ? [...scope.querySelectorAll('[data-blockers],nav,aside,footer,[role=toolbar],.storm-sim-bar,button,a,select,input[type=range]')].filter(el =>
      el !== proxy && !el.contains(host) && !el.contains(panel) && !el.closest('.scene-intro-live')) : []
    const bounds = obstacles.map(el => el.getBoundingClientRect()).filter(r => r.width && r.height)
    // Keep a persistent side rail available without moving the bar into the
    // scene's central subject. Bottom controls are handled after measuring it.
    if (rect) for (const r of bounds) {
      if (r.height < rect.height * .35 || r.width > rect.width * .4) continue
      if (r.left > rect.left + rect.width * .55) right = Math.min(right, r.left - 10)
      else if (r.right < rect.left + rect.width * .45) left = Math.max(left, r.right + 10)
    }
    const maxWidth = window.innerWidth <= 1440 || window.innerHeight <= 900 ? 800 : 860
    const width = Math.max(1, Math.min(maxWidth, right - left - 24))
    panel.style.width = `${width}px`
    panel.style.left = `${Math.max(12, left + (right - left - width) / 2)}px`
    let bottom = Math.max(12, window.innerHeight - (rect?.bottom || window.innerHeight) + 12)
    const height = panel.getBoundingClientRect().height
    const panelLeft = Number.parseFloat(panel.style.left)
    const floor = Math.max(12, rect?.top || 0)
    const obstaclesRect = bounds.filter(r =>
      r.top > (rect?.top || 0) + (rect?.height || window.innerHeight) * .55 && r.left < panelLeft + width && r.right > panelLeft)
    for (const r of obstaclesRect.sort((a, b) => b.bottom - a.bottom)) {
      const top = window.innerHeight - bottom - height
      if (r.bottom > top - 10 && r.top < top + height + 10) bottom = window.innerHeight - r.top + 10
    }
    panel.style.bottom = `${Math.min(bottom, Math.max(12, window.innerHeight - height - floor))}px`
    if (proxy) {
      const p = panel.getBoundingClientRect(), h = host.getBoundingClientRect()
      const sx = h.width / (host.clientWidth || h.width || 1), sy = h.height / (host.clientHeight || h.height || 1)
      proxy.style.cssText = `position:absolute;pointer-events:none;visibility:hidden;left:${(p.left - h.left) / sx}px;top:${(p.top - h.top) / sy}px;width:${p.width / sx}px;height:${p.height / sy}px`
    }
  }
  const schedule = () => { if (frame == null) frame = window.requestAnimationFrame(place) }
  const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(schedule) : null
  observer?.observe(panel)
  if (scope) observer?.observe(scope)
  window.addEventListener('resize', schedule)
  window.addEventListener('scroll', schedule, true)
  place()
  return () => {
    if (frame != null) window.cancelAnimationFrame(frame)
    observer?.disconnect()
    window.removeEventListener('resize', schedule)
    window.removeEventListener('scroll', schedule, true)
    proxy?.remove()
  }
}
