import { buildLandmarkMesh, updateLandmarkMesh } from './landmarks.js'

const registry = new WeakMap()
const noop = { update() {}, setVisible() {}, remove() {} }
const t293d03LandmarkTriangleBudget = 20_000
function t293d03TriangleCount(root) {
  let triangles=0
  root.traverse(object=>{
    if(!object.isMesh) return
    const position=object.geometry?.attributes?.position
    const count=object.geometry?.index?.count??position?.count??0
    triangles+=count/3*(object.isInstancedMesh?object.count:1)
  })
  return triangles
}
function stormLevel(){try{const raw=globalThis.sessionStorage?.getItem('sw-platform:storm-sim:v1')||globalThis.sessionStorage?.getItem('sw_storm_sim');if(!raw)return 0;const data=JSON.parse(raw);const mm=Number(data?.rainMmH);if(Number.isFinite(mm))return mm>=70?3:mm>=35?2:mm>=8?1:0;const p=String(data?.preset||'');if(p==='extreme')return 3;if(p==='heavy')return 2;if(p==='moderate')return 1;const value=JSON.stringify(data);return /特大暴雨/.test(value)?3:/大暴雨/.test(value)?2:/中雨|暴雨/.test(value)?1:0}catch{return 0}}

export function addThreeLandmarkLayer(map, ml, id, opts = {}) {
  const { items = [], lowEnd = false, enabled = true } = opts
  const t293d03LowGpu=Boolean(lowEnd||opts.lowGpu)
  if (enabled === false || !map || !ml || !id) return noop
  let byId = registry.get(map)
  if (!byId) { byId = new Map(); registry.set(map, byId) }
  const prior = byId.get(id)
  if (prior) { prior.update(items); return prior }
  if (map.getLayer?.(id)) return noop

  let data = items, THREE, scene, camera, renderer, active = true, visible = true, groupEntries = []
  let t293d03PulseFrame=0
  let t293d03Detail = 'high'
  const t293d03DetailForZoom = () => t293d03LowGpu || (Number.isFinite(Number(map.getZoom?.())) && Number(map.getZoom()) < 12.25) ? 'low' : 'high'
  const t293d03Distance=item=>{
    const t293d03Center=map.getCenter?.()
    if(!t293d03Center) return 0
    return Math.hypot((Number(item.lng)-t293d03Center.lng)*Math.cos(t293d03Center.lat*Math.PI/180),Number(item.lat)-t293d03Center.lat)
  }
  const t293d03DetailForItem=item=>t293d03Detail==='high'&&t293d03Distance(item)<.12?'high':'low'
  t293d03Detail = t293d03DetailForZoom()
  let lastPulseFrame = 0, needsPulse = false, rainLevel = stormLevel()
  function t293d03StormBrightness(group,t) {
    group.traverse(object=>{
      if(object.name==='clarifier-water'||object.name==='gate-water-glow'||object.name==='waterplant-beacon') {
        object.material.emissiveIntensity=rainLevel ? .7+rainLevel*.35+Math.sin(t*.004*(1+rainLevel))*.25 : .9
      }
    })
  }
  const handleStorm=event=>{
    const t293d03Rain=event?.detail?.rainMmH??event?.detail?.state?.rainMmH
    rainLevel=t293d03Rain!=null&&Number.isFinite(Number(t293d03Rain))?(Number(t293d03Rain)>=70?3:Number(t293d03Rain)>=35?2:Number(t293d03Rain)>=8?1:0):stormLevel()
    for(const entry of groupEntries)t293d03StormBrightness(entry.group,0)
    if(!needsPulse&&!rainLevel) t293d03StopPulse()
    map.triggerRepaint?.()
  }
  const t293d03PulseFps=()=>t293d03LowGpu ? 8 + rainLevel * 4 : 15 + rainLevel * 12
  function t293d03StopPulse() {
    if(t293d03PulseFrame&&typeof cancelAnimationFrame==='function') cancelAnimationFrame(t293d03PulseFrame)
    t293d03PulseFrame=0
  }
  function t293d03SchedulePulse() {
    if(t293d03PulseFrame||!active||!visible||!(needsPulse||rainLevel)||typeof requestAnimationFrame!=='function') return
    t293d03PulseFrame=requestAnimationFrame(t293d03Now=>{
      t293d03PulseFrame=0
      if(!active||!visible||!(needsPulse||rainLevel)) return
      if(t293d03Now-lastPulseFrame>=1000/t293d03PulseFps()) map.triggerRepaint?.()
      else t293d03SchedulePulse()
    })
  }
  const layer = {
    id, type: 'custom', renderingMode: '3d',
    onAdd(mapInstance, gl) {
      import('three').then(module => {
        if (!active) return
        THREE = module.default || module
        scene = new THREE.Scene(); camera = new THREE.Camera()
        renderer = new THREE.WebGLRenderer({ canvas: mapInstance.getCanvas(), context: gl, antialias: !t293d03LowGpu })
        renderer.autoClear = false
        scene.add(new THREE.HemisphereLight(0xa5d6ff, 0x10253d, t293d03LowGpu ? 0.85 : 1.25))
        const sun = new THREE.DirectionalLight(0xe5f4ff, t293d03LowGpu ? 0.95 : 1.45); sun.position.set(-30, 60, 40); scene.add(sun)
        rebuild()
        mapInstance.triggerRepaint?.()
      }).catch(() => { handle.remove() })
    },
    render(gl, matrixOrOptions) {
      if (!active || !visible || !THREE || !renderer || !camera) return
      const matrix = Array.isArray(matrixOrOptions) || ArrayBuffer.isView(matrixOrOptions)
        ? matrixOrOptions
        : matrixOrOptions?.defaultProjectionData?.mainMatrix || matrixOrOptions?.mainMatrix
      if (!matrix) return
      camera.projectionMatrix.fromArray(matrix)
      const now = typeof performance !== 'undefined' ? performance.now() : Date.now()
      if ((needsPulse || rainLevel) && now - lastPulseFrame >= 1000 / t293d03PulseFps()) {
        lastPulseFrame = now
        for (const entry of groupEntries) if (entry.item) {
          updateLandmarkMesh(THREE, entry.group, entry.item, now * (1 + rainLevel * .65))
          if(rainLevel) t293d03StormBrightness(entry.group,now)
        }
      }
      renderer.resetState()
      renderer.render(scene, camera)
      t293d03SchedulePulse()
    },
    onRemove() {
      t293d03Detach()
      t293d03StopPulse()
      disposeMeshes()
      renderer?.dispose?.();renderer=null
    },
  }
  function disposeMeshes() {
    if (!scene || !THREE) return
    for (const { group } of groupEntries) {
      group.userData.t293d03Dispose?.()
      scene.remove(group)
    }
    groupEntries = []; needsPulse = false
  }
  function rebuild() {
    if (!THREE || !scene) return
    t293d03StopPulse()
    const t293d03EntryKey=item=>JSON.stringify([item.kind,item.id??'',Number(item.lng),Number(item.lat)])
    const t293d03Previous=new Map(groupEntries.map(entry=>[t293d03EntryKey(entry.item),entry]))
    const t293d03Unused=new Set(groupEntries.map(entry=>entry.group))
    groupEntries=[]
    let t293d03UsedTriangles=0
    const t293d03Budget=t293d03LowGpu?t293d03LandmarkTriangleBudget/2:t293d03LandmarkTriangleBudget
    const t293d03Candidates=(data||[]).filter(item=>item&&Number.isFinite(Number(item.lng))&&Number.isFinite(Number(item.lat)))
      .sort((a,b)=>Number(/fault|danger|over|alert|故障|超限|告警/i.test(String(b.state||'')))-Number(/fault|danger|over|alert|故障|超限|告警/i.test(String(a.state||'')))||t293d03Distance(a)-t293d03Distance(b))
    for (const item of t293d03Candidates) {
      // Every simplified mark includes a 252-triangle plinth/halo; avoid building rejected tails.
      if(t293d03Budget-t293d03UsedTriangles<252) break
      if (!Number.isFinite(Number(item.lng)) || !Number.isFinite(Number(item.lat))) continue
      const coordinate = ml.MercatorCoordinate.fromLngLat([Number(item.lng), Number(item.lat)], 0)
      let t293d03Lod=t293d03DetailForItem(item)
      const t293d03Prior=t293d03Previous.get(t293d03EntryKey(item))
      if(t293d03Prior) t293d03Previous.delete(t293d03EntryKey(item))
      let group = t293d03Prior?.group.userData.t293d03Lod===t293d03Lod?t293d03Prior.group:buildLandmarkMesh(THREE, { ...item, __t293d03Lod: t293d03Lod })
      let t293d03Triangles=t293d03TriangleCount(group)
      if(t293d03UsedTriangles+t293d03Triangles>t293d03Budget&&t293d03Lod==='high') {
        if(!t293d03Unused.has(group)) group.userData.t293d03Dispose?.()
        t293d03Lod='low'
        group=t293d03Prior?.group.userData.t293d03Lod==='low'?t293d03Prior.group:buildLandmarkMesh(THREE,{...item,__t293d03Lod:t293d03Lod})
        t293d03Triangles=t293d03TriangleCount(group)
      }
      if(t293d03UsedTriangles+t293d03Triangles>t293d03Budget) {
        if(!t293d03Unused.has(group)) group.userData.t293d03Dispose?.()
        continue
      }
      t293d03Unused.delete(group)
      t293d03UsedTriangles+=t293d03Triangles
      group.position.set(coordinate.x, coordinate.y, coordinate.z)
      group.rotation.x = Math.PI / 2
      // Mildly exaggerate local metre geometry so marks remain legible in the regional 3D view.
      group.scale.setScalar(coordinate.meterInMercatorCoordinateUnits() * 28)
      if(group.parent!==scene) scene.add(group)
      updateLandmarkMesh(THREE, group, item, 0)
      t293d03StormBrightness(group,0)
      groupEntries.push({ item, group })
    }
    for(const t293d03Group of t293d03Unused) {scene.remove(t293d03Group);t293d03Group.userData.t293d03Dispose?.()}
    needsPulse = groupEntries.some(({ item,group }) => group.userData.pulse||/fault|danger|over|alert|故障|超限|告警/i.test(String(item.state || '')))
  }
  function t293d03HandleZoom() {
    const t293d03Next = t293d03DetailForZoom()
    if (t293d03Next === t293d03Detail) return
    t293d03Detail = t293d03Next
    rebuild()
    map.triggerRepaint?.()
  }
  function t293d03Detach() {
    active=false
    if(typeof window!=='undefined'){window.removeEventListener('sw:storm-change',handleStorm);window.removeEventListener('sw-platform:storm-sim-change',handleStorm);window.removeEventListener('storage',handleStorm)}
    map.off?.('remove',onMapRemove)
    map.off?.('zoom',t293d03HandleZoom)
    map.off?.('moveend',t293d03HandleMove)
    byId.delete(id)
  }
  const handle = {
    update(nextItems) { if (!active) return; data = nextItems || []; rebuild(); map.triggerRepaint?.() },
    setVisible(vis) { if(!active)return;visible = !!vis; if (visible) map.triggerRepaint?.();else t293d03StopPulse() },
    remove() {
      if (!active) return
      t293d03Detach()
      t293d03StopPulse()
      try { if (map.getLayer?.(id)) map.removeLayer(id); else layer.onRemove() } catch { layer.onRemove() }
    },
  }
  const onMapRemove = () => handle.remove()
  const t293d03HandleMove=()=>{t293d03Detail=t293d03DetailForZoom();rebuild();map.triggerRepaint?.()}
  byId.set(id, handle)
  if(typeof window!=='undefined'){window.addEventListener('sw:storm-change',handleStorm);window.addEventListener('sw-platform:storm-sim-change',handleStorm);window.addEventListener('storage',handleStorm)}
  map.on?.('remove',onMapRemove)
  map.on?.('zoom',t293d03HandleZoom)
  map.on?.('moveend',t293d03HandleMove)
  map.addLayer(layer)
  return handle
}
