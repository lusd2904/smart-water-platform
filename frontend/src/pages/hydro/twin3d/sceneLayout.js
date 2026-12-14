import * as THREE from 'three'

// Fit the eight model corners against both FOV axes, reserving space for HUD overlays.
// The shared sphere fit only uses vertical FOV and leaves narrow panels too far away.
export function watchModelFrame(engine, objects, { views, direction, insets, activeView = () => 'all' }) {
  const box = new THREE.Box3()
  for (const object of objects) if (object?.isObject3D) box.expandByObject(object)
  if (box.isEmpty()) return () => {}
  const center = box.getCenter(new THREE.Vector3())
  const forward = new THREE.Vector3(...direction).normalize()
  const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), forward).normalize()
  const up = new THREE.Vector3().crossVectors(forward, right).normalize()
  const corners = []
  for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) corners.push(new THREE.Vector3(x, y, z).sub(center))
  let frame = 0
  const fit = () => {
    if (engine.disposed) return
    const width = engine.host.clientWidth, height = engine.host.clientHeight
    if (!width || !height) return
    engine.resize()
    const padding = typeof insets === 'function' ? insets(width, height) : insets
    // Keep the scene usable even when a dashboard panel is temporarily very short.
    const top = Math.min(padding.top || 0, height * .35), bottom = Math.min(padding.bottom || 0, height * .35)
    const left = Math.min(padding.left || 0, width * .2), rightInset = Math.min(padding.right || 0, width * .2)
    const tanY = Math.tan(THREE.MathUtils.degToRad(engine.camera.fov / 2)), tanX = tanY * width / height
    const spanX = 1 - (left + rightInset) / width, spanY = 1 - (top + bottom) / height
    const offsetX = (left - rightInset) / width, offsetY = (bottom - top) / height
    let distance = 1
    for (const corner of corners) {
      const depth = corner.dot(forward)
      distance = Math.max(distance, depth + Math.abs(corner.dot(right) + offsetX * depth * tanX) * 1.12 / (tanX * spanX), depth + Math.abs(corner.dot(up) + offsetY * depth * tanY) * 1.12 / (tanY * spanY))
    }
    const target = center.clone().addScaledVector(right, -offsetX * distance * tanX).addScaledVector(up, -offsetY * distance * tanY)
    const position = target.clone().addScaledVector(forward, distance)
    views.all = { ...views.all, position, target }
    engine.setViews(views)
    engine.camera.far = Math.max(engine.camera.far, distance + box.getSize(new THREE.Vector3()).length() * 2)
    engine.camera.updateProjectionMatrix()
    if (activeView() === 'all') {
      engine.animations.length = 0
      engine.flyTo(position, target, 0)
    }
  }
  const observer = new ResizeObserver(() => { cancelAnimationFrame(frame); frame = requestAnimationFrame(fit) })
  observer.observe(engine.host)
  fit()
  return () => { observer.disconnect(); cancelAnimationFrame(frame) }
}

// Keep only two key labels plus the selected/hovered point. Mirror HUD blockers into
// the host because the shared engine looks for blockers inside that host only.
export function createSceneLabels(engine, entries, activeIds) {
  engine.setLabels(entries)
  const keyEntries = entries.map((entry, index) => ({ entry, index })).sort((a, b) => b.entry.priority - a.entry.priority).slice(0, 2)
  const stage = engine.host.closest('.hyd-3d-stage') || engine.host.parentElement
  const blockers = document.createElement('div')
  blockers.style.cssText = 'position:absolute;inset:0;pointer-events:none;visibility:hidden'
  engine.host.appendChild(blockers)
  const update = () => {
    const ids = activeIds().filter(id => id != null).map(String)
    const visible = new Set(entries.map((entry, index) => ids.includes(String(entry.dataId)) ? index : -1).filter(index => index >= 0).slice(0, 3))
    for (const { index } of keyEntries) if (visible.size < 3) visible.add(index)
    engine.labels.items.forEach((label, index) => {
      label.hidden = !visible.has(index)
      label.priority = ids.includes(String(entries[index]?.dataId)) ? 9 : entries[index]?.priority || 1
    })
    const canvas = engine.renderer.domElement, rect = canvas.getBoundingClientRect()
    const scaleX = rect.width / Math.max(1, canvas.clientWidth), scaleY = rect.height / Math.max(1, canvas.clientHeight)
    const sources = [...stage.querySelectorAll('[data-blockers]')].filter(element => !engine.host.contains(element))
    while (blockers.children.length > sources.length) blockers.lastChild.remove()
    sources.forEach((source, index) => {
      let proxy = blockers.children[index]
      if (!proxy) { proxy = document.createElement('div'); proxy.setAttribute('data-blockers', ''); blockers.appendChild(proxy) }
      const r = source.getBoundingClientRect()
      proxy.style.cssText = `position:absolute;left:${(r.left - rect.left) / (scaleX || 1)}px;top:${(r.top - rect.top) / (scaleY || 1)}px;width:${r.width / (scaleX || 1)}px;height:${r.height / (scaleY || 1)}px`
    })
  }
  update()
  return { update, dispose() { blockers.remove(); engine.setLabels([]) } }
}
