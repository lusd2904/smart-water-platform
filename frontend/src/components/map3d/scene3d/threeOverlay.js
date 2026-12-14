import { buildLandmarkMesh, updateLandmarkMesh } from './landmarks.js'

const registry = new WeakMap()
const noop = { update() {}, setVisible() {}, remove() {} }
function stormLevel(){try{const raw=globalThis.sessionStorage?.getItem('sw-platform:storm-sim:v1')||globalThis.sessionStorage?.getItem('sw_storm_sim');if(!raw)return 0;const data=JSON.parse(raw);const mm=Number(data?.rainMmH);if(Number.isFinite(mm))return mm>=70?3:mm>=35?2:mm>=8?1:0;const p=String(data?.preset||'');if(p==='extreme')return 3;if(p==='heavy')return 2;if(p==='moderate')return 1;const value=JSON.stringify(data);return /特大暴雨/.test(value)?3:/大暴雨/.test(value)?2:/中雨|暴雨/.test(value)?1:0}catch{return 0}}

export function addThreeLandmarkLayer(map, ml, id, opts = {}) {
  const { items = [], lowEnd = false } = opts
  if (lowEnd === true) return noop
  if (!map || !ml || !id) return noop
  let byId = registry.get(map)
  if (!byId) { byId = new Map(); registry.set(map, byId) }
  const prior = byId.get(id)
  if (prior) { prior.update(items); return prior }
  if (map.getLayer?.(id)) return noop

  let data = items, THREE, scene, camera, renderer, active = true, visible = true, groupEntries = []
  let lastPulseFrame = 0, needsPulse = false, rainLevel = stormLevel()
  const handleStorm=()=>{rainLevel=stormLevel();map.triggerRepaint?.()}
  const layer = {
    id, type: 'custom', renderingMode: '3d',
    onAdd(mapInstance, gl) {
      import('three').then(module => {
        if (!active) return
        THREE = module.default || module
        scene = new THREE.Scene(); camera = new THREE.Camera()
        renderer = new THREE.WebGLRenderer({ canvas: mapInstance.getCanvas(), context: gl, antialias: true })
        renderer.autoClear = false
        scene.add(new THREE.HemisphereLight(0xa5d6ff, 0x10253d, 1.25))
        const sun = new THREE.DirectionalLight(0xe5f4ff, 1.45); sun.position.set(-30, 60, 40); scene.add(sun)
        rebuild()
        mapInstance.triggerRepaint?.()
      }).catch(() => { active = false })
    },
    render(gl, matrixOrOptions) {
      if (!active || !visible || !THREE || !renderer || !camera) return
      const matrix = Array.isArray(matrixOrOptions) || ArrayBuffer.isView(matrixOrOptions)
        ? matrixOrOptions
        : matrixOrOptions?.defaultProjectionData?.mainMatrix || matrixOrOptions?.mainMatrix
      if (!matrix) return
      camera.projectionMatrix.fromArray(matrix)
      const now = typeof performance !== 'undefined' ? performance.now() : Date.now()
      if ((needsPulse || rainLevel) && now - lastPulseFrame >= 1000 / (15 + rainLevel * 12)) {
        lastPulseFrame = now
        for (const entry of groupEntries) if (entry.item) { updateLandmarkMesh(THREE, entry.group, entry.item, now * (1 + rainLevel * .65)); if(rainLevel){entry.group.traverse(object=>{if(object.name==='clarifier-water'||object.name==='gate-water-glow'||object.name==='waterplant-beacon'){object.material.emissiveIntensity=.7+rainLevel*.35+Math.sin(now*.004*(1+rainLevel))*.25}})} }
        map.triggerRepaint?.()
      }
      renderer.resetState()
      renderer.render(scene, camera)
    },
    onRemove() { disposeMeshes() },
  }
  function disposeMeshes() {
    if (!scene || !THREE) return
    for (const { group } of groupEntries) {
      group.traverse(object => { if (Array.isArray(object.material)) object.material.forEach(m => m.dispose?.()); else object.material?.dispose?.() })
      scene.remove(group)
    }
    groupEntries = []; needsPulse = false
  }
  function rebuild() {
    if (!THREE || !scene) return
    disposeMeshes()
    for (const item of data || []) {
      if (!Number.isFinite(Number(item.lng)) || !Number.isFinite(Number(item.lat))) continue
      const coordinate = ml.MercatorCoordinate.fromLngLat([Number(item.lng), Number(item.lat)], 0)
      const group = buildLandmarkMesh(THREE, item)
      group.position.set(coordinate.x, coordinate.y, coordinate.z)
      group.rotation.x = Math.PI / 2
      // Mildly exaggerate local metre geometry so marks remain legible in the regional 3D view.
      group.scale.setScalar(coordinate.meterInMercatorCoordinateUnits() * 28)
      scene.add(group); updateLandmarkMesh(THREE, group, item, 0)
      groupEntries.push({ item, group })
    }
    needsPulse = groupEntries.some(({ item }) => /fault|danger|over|alert|故障|超限|告警/i.test(String(item.state || '')))
  }
  const handle = {
    update(nextItems) { if (!active) return; data = nextItems || []; rebuild(); map.triggerRepaint?.() },
    setVisible(vis) { visible = !!vis; if (visible) map.triggerRepaint?.() },
    remove() {
      if (!active) return
      active = false
      if(typeof window!=='undefined'){window.removeEventListener('sw:storm-change',handleStorm);window.removeEventListener('sw-platform:storm-sim-change',handleStorm);window.removeEventListener('storage',handleStorm)}
      map.off?.('remove',onMapRemove)
      try { if (map.getLayer?.(id)) map.removeLayer(id); else disposeMeshes() } catch { disposeMeshes() }
      byId.delete(id)
    },
  }
  const onMapRemove = () => handle.remove()
  byId.set(id, handle)
  if(typeof window!=='undefined'){window.addEventListener('sw:storm-change',handleStorm);window.addEventListener('sw-platform:storm-sim-change',handleStorm);window.addEventListener('storage',handleStorm)}
  map.on?.('remove',onMapRemove)
  map.addLayer(layer)
  return handle
}
