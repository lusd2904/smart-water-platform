// A04 task 3: CPU scene checks; no browser, network or WebGL context.
export default async ({ root, readFile, join }) => {
  const t293d03Paths = { city: 'src/components/map3d/scene3d/cityBase.js', landmarks: 'src/components/map3d/scene3d/landmarks.js', overlay: 'src/components/map3d/scene3d/threeOverlay.js' }
  const [t293d03City, t293d03Landmarks, t293d03Overlay] = await Promise.all(Object.values(t293d03Paths).map(t293d03Path => readFile(join(root, t293d03Path), 'utf8')))
  const t293d03Assert = (t293d03Condition, t293d03Message) => { if (!t293d03Condition) throw new Error('T29-3D-03：' + t293d03Message) }
  const t293d03Require = (t293d03Source, t293d03Pattern, t293d03Message) => t293d03Assert(t293d03Pattern.test(t293d03Source), t293d03Message)
  for (const t293d03Source of [t293d03City, t293d03Landmarks, t293d03Overlay]) t293d03Assert(!/Math\s*\.\s*random\s*\(|TextureLoader|CanvasTexture|DataTexture|\b(?:setTimeout|setInterval)\s*\(/.test(t293d03Source), '不得添加随机数、纹理加载器或定时器')
  t293d03Require(t293d03City, /export function applyCity3DStyle\(map,opts=\{\}\)/, '城市导出签名')
  t293d03Require(t293d03City, /function\* buildingFeatures[\s\S]*?yield null[\s\S]*?now\(\)-start<5[\s\S]*?requestAnimationFrame\(run\)/, '建筑拒绝采样与 5ms 分帧预算')
  t293d03Require(t293d03City, /t293d03Parks\.index/, '绿地必须参与建筑排除索引')
  t293d03Require(t293d03Landmarks, /export function buildLandmarkMesh\(THREE, item = \{\}\)/, '地标构建签名')
  t293d03Require(t293d03Landmarks, /export function updateLandmarkMesh\(THREE, mesh, item = \{\}, t = 0\)/, '地标更新签名')
  t293d03Require(t293d03Overlay, /export function addThreeLandmarkLayer\(map, ml, id, opts = \{\}\)/, '地标图层签名')
  t293d03Require(t293d03Overlay, /update\(nextItems\)[\s\S]*?setVisible\(vis\)[\s\S]*?remove\(\)/, '图层句柄')
  t293d03Require(t293d03Overlay, /t293d03LandmarkTriangleBudget = 20_000/, '整层面数预算')
  t293d03Require(t293d03Overlay, /t293d03LowGpu \? 8 \+ rainLevel \* 4/, '低端动画帧率')
  const [THREE, { buildLandmarkMesh, updateLandmarkMesh }, { applyCity3DStyle }, { pathToFileURL }] = await Promise.all([import('three'), import('../../src/components/map3d/scene3d/landmarks.js'), import('../../src/components/map3d/scene3d/cityBase.js'), import('node:url')])
  const t293d03Triangles = t293d03Root => {
    let t293d03Count = 0
    t293d03Root.traverse(t293d03Object => { if (t293d03Object.isMesh) t293d03Count += (t293d03Object.geometry.index?.count ?? t293d03Object.geometry.attributes.position.count) / 3 * (t293d03Object.isInstancedMesh ? t293d03Object.count : 1) })
    return t293d03Count
  }
  const t293d03RequiredParts = {
    wwtp: ['clarifier-water', 'clarifier-bridge', 'clarifier-drive', 'wwtp-aeration-gallery', 'aeration-header', 'deodor-tower'],
    waterplant: ['v-filter-slope', 'v-filter-channel', 'clearwell-cover', 'dosing-room', 'waterplant-beacon'],
    dam: ['gravity-dam', 'spillway-channel', 'dam-bridge', 'dam-hoist-frame'], pump: ['pump-house', 'vertical-motor', 'pump-common-header', 'pump-roof-truss'],
    gate: ['gate-pier', 'gate-leaf', 'gate-hoist-frame', 'gate-hoist-spindle', 'gate-water-glow'],
    rural: ['eco-unit', 'constructed-wetland', 'wetland-reeds', 'solar-panel', 'solar-support'], beacon: ['beacon-mast', 'beacon-sensor-cap', 'beacon-rtu', 'alert-beam', 'alert-pulse'],
  }
  const t293d03Counts = []
  for (const [t293d03Kind, t293d03Parts] of Object.entries(t293d03RequiredParts)) {
    const t293d03High = buildLandmarkMesh(THREE, { kind: t293d03Kind }), t293d03Low = buildLandmarkMesh(THREE, { kind: t293d03Kind, lowGpu: true })
    try {
      const t293d03HighCount = t293d03Triangles(t293d03High), t293d03LowCount = t293d03Triangles(t293d03Low)
      t293d03Assert(t293d03HighCount <= 2_000, t293d03Kind + ' 超过单座 2000 面：' + t293d03HighCount)
      t293d03Assert(t293d03LowCount < t293d03HighCount * .7, t293d03Kind + ' 低端模型未减少 30% 面数')
      t293d03Assert(t293d03High.name === 'landmark-' + t293d03Kind, '保留模型名称')
      for (const t293d03Part of t293d03Parts) t293d03Assert(t293d03High.getObjectByName(t293d03Part), t293d03Kind + ' 缺少 ' + t293d03Part)
      for (const t293d03Field of ['halo', 'basePulse', 'categoryColor', 'materials', 'isAlert', 'item']) t293d03Assert(t293d03Field in t293d03High.userData, '保留 userData.' + t293d03Field)
      if (t293d03Kind === 'beacon') t293d03Assert(t293d03High.userData.pulse && t293d03High.userData.alertBeam, '保留告警脉冲及光束引用')
      if (['wwtp', 'gate'].includes(t293d03Kind)) {
        let t293d03Batched = false
        t293d03High.traverse(t293d03Object => { if (t293d03Object.isInstancedMesh && t293d03Object.count > 1) t293d03Batched = true })
        t293d03Assert(t293d03Batched, '重复池体或闸墩必须实例化')
      }
      const t293d03NormalColor = t293d03Low.userData.halo.material.color.getHex()
      updateLandmarkMesh(THREE, t293d03High, { kind: t293d03Kind, state: 'fault' }, 120)
      t293d03Assert(t293d03High.userData.isAlert && t293d03High.userData.halo.material.color.getHex() === 0xff4d4f, '故障光环更新')
      t293d03Assert(t293d03Low.userData.halo.material.color.getHex() === t293d03NormalColor, '动态材质不得串色')
      t293d03Counts.push(t293d03Kind + ':' + t293d03HighCount + '/' + t293d03LowCount)
    } finally { t293d03High.userData.t293d03Dispose(); t293d03Low.userData.t293d03Dispose() }
  }
  // A shared resource survives its first owner and is disposed once by its last owner.
  const t293d03First = buildLandmarkMesh(THREE, { kind: 'wwtp' }), t293d03Second = buildLandmarkMesh(THREE, { kind: 'wwtp' })
  const t293d03SharedGeometry = t293d03First.getObjectByName('bio-tank').geometry, t293d03SharedMaterial = t293d03First.getObjectByName('bio-tank').material
  t293d03Assert(t293d03Second.getObjectByName('bio-tank').geometry === t293d03SharedGeometry && t293d03Second.getObjectByName('bio-tank').material === t293d03SharedMaterial, '几何与静态材质缓存共享')
  let t293d03GeometryDisposed = 0, t293d03MaterialDisposed = 0, t293d03InstanceDisposed = 0
  t293d03SharedGeometry.addEventListener('dispose', () => t293d03GeometryDisposed++)
  t293d03SharedMaterial.addEventListener('dispose', () => t293d03MaterialDisposed++)
  t293d03First.getObjectByName('secondary-clarifier').addEventListener('dispose', () => t293d03InstanceDisposed++)
  t293d03First.userData.t293d03Dispose()
  t293d03Assert(t293d03GeometryDisposed === 0 && t293d03MaterialDisposed === 0 && t293d03InstanceDisposed === 1, '首个实例释放不能破坏共享资源')
  t293d03Second.userData.t293d03Dispose(); t293d03Second.userData.t293d03Dispose()
  t293d03Assert(t293d03GeometryDisposed === 1 && t293d03MaterialDisposed === 1, '最后拥有者释放资源且 dispose 幂等')

  const t293d03GlobalNames = ['requestAnimationFrame', 'cancelAnimationFrame', 'window', 'sessionStorage', 't293d03TestThree']
  const t293d03Globals = new Map(t293d03GlobalNames.map(t293d03Name => [t293d03Name, Object.getOwnPropertyDescriptor(globalThis, t293d03Name)]))
  const t293d03Frames = new Map(), t293d03WindowListeners = new Map(), t293d03Renderers = [], t293d03Handles = []
  let t293d03FrameId = 0
  const t293d03Map = () => ({
    layers: new Map(), sources: new Map(), listeners: new Map(), zoom: 14, center: { lng: 120.62, lat: 31.31 }, repaints: 0,
    getStyle() { return { layers: [...this.layers.values()] } }, getLayer(t293d03Id) { return this.layers.get(t293d03Id) },
    addLayer(t293d03Layer) { this.layers.set(t293d03Layer.id, t293d03Layer); t293d03Layer.onAdd?.(this, {}) },
    removeLayer(t293d03Id) { const t293d03Layer = this.layers.get(t293d03Id); this.layers.delete(t293d03Id); t293d03Layer?.onRemove?.() },
    getSource(t293d03Id) { return this.sources.get(t293d03Id) }, addSource(t293d03Id, t293d03Spec) { this.sources.set(t293d03Id, { ...t293d03Spec, setData(t293d03Data) { this.data = t293d03Data } }) }, removeSource(t293d03Id) { this.sources.delete(t293d03Id) },
    setPaintProperty(t293d03Id, t293d03Key, t293d03Value) { this.layers.get(t293d03Id).paint[t293d03Key] = t293d03Value },
    setLayoutProperty(t293d03Id, t293d03Key, t293d03Value) { const t293d03Layer = this.layers.get(t293d03Id); t293d03Layer.layout ||= {}; t293d03Layer.layout[t293d03Key] = t293d03Value },
    on(t293d03Event, t293d03Fn) { if (!this.listeners.has(t293d03Event)) this.listeners.set(t293d03Event, new Set()); this.listeners.get(t293d03Event).add(t293d03Fn) }, off(t293d03Event, t293d03Fn) { this.listeners.get(t293d03Event)?.delete(t293d03Fn) },
    emit(t293d03Event) { for (const t293d03Fn of [...this.listeners.get(t293d03Event) || []]) t293d03Fn() }, triggerRepaint() { this.repaints++ }, getZoom() { return this.zoom }, getCenter() { return this.center }, getCanvas() { return {} },
  })
  const t293d03FlushFrames = () => {
    let t293d03Steps = 0
    while (t293d03Frames.size) {
      t293d03Assert(++t293d03Steps < 2000, '城市生成必须有限收敛')
      const [t293d03Id, t293d03Fn] = t293d03Frames.entries().next().value
      t293d03Frames.delete(t293d03Id); t293d03Fn(t293d03Steps * 16)
    }
  }
  try {
    globalThis.requestAnimationFrame = t293d03Fn => { t293d03Frames.set(++t293d03FrameId, t293d03Fn); return t293d03FrameId }
    globalThis.cancelAnimationFrame = t293d03Id => t293d03Frames.delete(t293d03Id)
    globalThis.sessionStorage = { getItem: () => null }
    globalThis.window = {
      addEventListener(t293d03Event, t293d03Fn) { if (!t293d03WindowListeners.has(t293d03Event)) t293d03WindowListeners.set(t293d03Event, new Set()); t293d03WindowListeners.get(t293d03Event).add(t293d03Fn) }, removeEventListener(t293d03Event, t293d03Fn) { t293d03WindowListeners.get(t293d03Event)?.delete(t293d03Fn) },
    }
    const t293d03CityMap = t293d03Map(), t293d03CityHandle = applyCity3DStyle(t293d03CityMap)
    t293d03Handles.push(t293d03CityHandle)
    t293d03Assert(t293d03CityMap.getSource('scene3d-city-buildings').data.features.length === 0 && t293d03Frames.size === 1, '城市建筑必须延迟到帧内生成')
    t293d03FlushFrames()
    const t293d03Buildings = t293d03CityMap.getSource('scene3d-city-buildings').data.features, t293d03Parks = t293d03CityMap.getSource('scene3d-city-parks').data.features
    t293d03Assert(t293d03Buildings.length >= 1400 && t293d03Buildings.length <= 2800, '城市建筑数量兼容')
    t293d03Assert(t293d03Parks.some(t293d03Park => t293d03Park.properties.name.startsWith('太湖')) && t293d03Parks.some(t293d03Park => t293d03Park.properties.name.startsWith('运河')), '真实太湖与运河岸线旁必须存在绿带')
    t293d03Assert(t293d03Parks.some(t293d03Park => !t293d03Park.properties.greenbelt) && t293d03Parks.every(t293d03Park => t293d03Park.properties.isDemo && t293d03Park.properties.source === 'seed'), '城市公园与示意来源')
    const t293d03Inside = ([x, y], t293d03Ring) => {
      let t293d03Result = false
      for (let i = 0, j = t293d03Ring.length - 1; i < t293d03Ring.length; j = i++) { const [xi, yi] = t293d03Ring[i], [xj, yj] = t293d03Ring[j]; if ((yi > y) !== (yj > y) && x < (xj - xi) * (y - yi) / (yj - yi) + xi) t293d03Result = !t293d03Result }
      return t293d03Result
    }
    for (const t293d03Building of t293d03Buildings) for (const t293d03Park of t293d03Parks) t293d03Assert(!t293d03Building.geometry.coordinates[0].some(t293d03Point => t293d03Inside(t293d03Point, t293d03Park.geometry.coordinates[0])), '建筑不能进入绿地')
    const t293d03BuildingLayers = [...t293d03CityMap.layers.values()].filter(t293d03Layer => t293d03Layer.type === 'fill-extrusion')
    t293d03Assert(t293d03BuildingLayers.length === 3 && new Set(t293d03BuildingLayers.map(t293d03Layer => t293d03Layer.minzoom)).size === 3, '低中高层分级显示')
    for (const t293d03Zone of ['industrial', 'residential', 'core']) t293d03Assert(t293d03Buildings.some(t293d03Feature => t293d03Feature.properties.zone === t293d03Zone), '建筑分区 ' + t293d03Zone)
    t293d03Assert(t293d03Buildings.some(t293d03Feature => t293d03Feature.properties.lod === 'podium'), '裙房塔楼层次')
    t293d03CityHandle.setVisible(false)
    t293d03Assert([...t293d03CityMap.layers.values()].every(t293d03Layer => t293d03Layer.layout.visibility === 'none'), '城市整体显隐')
    t293d03CityHandle.remove(); t293d03CityHandle.remove()
    t293d03Assert(t293d03CityMap.layers.size === 0 && t293d03CityMap.sources.size === 0, '城市移除清理')
    const t293d03LowCityMap = t293d03Map(), t293d03LowCityHandle = applyCity3DStyle(t293d03LowCityMap, { lowGpu: true })
    t293d03Handles.push(t293d03LowCityHandle); t293d03FlushFrames()
    t293d03Assert(t293d03LowCityMap.getSource('scene3d-city-buildings').data.features.length < t293d03Buildings.length * .7, '低端城市减少建筑密度')
    t293d03LowCityHandle.remove()
    const t293d03CancelledMap = t293d03Map(), t293d03CancelledHandle = applyCity3DStyle(t293d03CancelledMap)
    t293d03CancelledHandle.remove(); t293d03Assert(t293d03Frames.size === 0, '城市提前移除取消帧任务')

    // Substitute only the GPU boundary, retaining real Three geometry and scene graphs.
    globalThis.t293d03TestThree = { ...THREE, WebGLRenderer: class {
      constructor(t293d03Options) { this.options = t293d03Options; this.disposed = 0; this.renders = 0; t293d03Renderers.push(this) }
      resetState() {} render(t293d03Scene) { this.scene = t293d03Scene; this.renders++ } dispose() { this.disposed++ }
    } }
    const t293d03LandmarkUrl = pathToFileURL(join(root, t293d03Paths.landmarks)).href
    const t293d03TestSource = t293d03Overlay.replace("from './landmarks.js'", 'from ' + JSON.stringify(t293d03LandmarkUrl)).replace("import('three')", 'Promise.resolve(globalThis.t293d03TestThree)')
    const { addThreeLandmarkLayer } = await import('data:text/javascript;base64,' + Buffer.from(t293d03TestSource).toString('base64'))
    const t293d03Ml = { MercatorCoordinate: { fromLngLat: ([x, y]) => ({ x, y, z: 0, meterInMercatorCoordinateUnits: () => .001 }) } }
    const t293d03Items = Array.from({ length: 70 }, (_, i) => ({ id: i, kind: Object.keys(t293d03RequiredParts)[i % 7], lng: 120.62 + i * .0002, lat: 31.31, state: i === 0 ? 'fault' : '' }))
    const t293d03OverlayMap = t293d03Map(), t293d03Handle = addThreeLandmarkLayer(t293d03OverlayMap, t293d03Ml, 'test-landmarks', { items: t293d03Items })
    t293d03Handles.push(t293d03Handle); await Promise.resolve()
    const t293d03Layer = t293d03OverlayMap.getLayer('test-landmarks'), t293d03Matrix = new THREE.Matrix4().toArray()
    t293d03Assert(t293d03Layer && t293d03Renderers.length === 1, '异步地标初始化')
    t293d03Layer.render({}, t293d03Matrix)
    const t293d03Renderer = t293d03Renderers[0], t293d03Scene = t293d03Renderer.scene
    const t293d03Original = t293d03Scene.children.find(t293d03Object => t293d03Object.userData.item?.id === 0)
    t293d03Assert(t293d03Original, '预算优先保留告警设施')
    t293d03Assert(t293d03Triangles(t293d03Scene) <= 20000 && t293d03Triangles(t293d03Scene) > 10000, '常规整层面数预算')
    t293d03Handle.update(t293d03Items); t293d03Assert(t293d03Scene.children.includes(t293d03Original), '更新相同地标应复用模型')
    t293d03OverlayMap.zoom = 10; t293d03OverlayMap.emit('zoom')
    t293d03Assert(t293d03Scene.children.filter(t293d03Object => t293d03Object.isGroup).every(t293d03Object => t293d03Object.userData.t293d03Lod === 'low'), '缩小切换简化地标')
    t293d03OverlayMap.zoom = 14; t293d03OverlayMap.emit('zoom'); t293d03Assert(t293d03Scene.children.some(t293d03Object => t293d03Object.userData.t293d03Lod === 'high'), '放大切回精细地标')
    t293d03OverlayMap.center = { lng: 121.2, lat: 31.31 }; t293d03OverlayMap.emit('moveend')
    t293d03Assert(t293d03Scene.children.filter(t293d03Object => t293d03Object.isGroup).every(t293d03Object => t293d03Object.userData.t293d03Lod === 'low'), '视距切换简化地标')
    const t293d03Water = t293d03Scene.getObjectByName('clarifier-water')
    for (const t293d03Fn of t293d03WindowListeners.get('sw:storm-change') || []) t293d03Fn({ detail: { rainMmH: 80 } })
    t293d03Assert(t293d03Water.material.emissiveIntensity > 1.5, '保留暴雨亮度联动')
    t293d03Layer.render({}, { defaultProjectionData: { mainMatrix: t293d03Matrix } })
    t293d03Handle.setVisible(false); t293d03Assert(t293d03Frames.size === 0, '隐藏停止动画帧')
    const t293d03Renders = t293d03Renderer.renders
    t293d03Layer.render({}, t293d03Matrix); t293d03Assert(t293d03Renderer.renders === t293d03Renders, '隐藏停止绘制')
    t293d03Handle.remove(); t293d03Handle.remove(); t293d03Assert(t293d03Renderer.disposed === 1 && !t293d03OverlayMap.layers.size, '渲染器仅释放一次')
    const t293d03LowMap = t293d03Map(), t293d03LowHandle = addThreeLandmarkLayer(t293d03LowMap, t293d03Ml, 'low-landmarks', { items: t293d03Items, lowEnd: true })
    t293d03Handles.push(t293d03LowHandle); await Promise.resolve(); t293d03LowMap.getLayer('low-landmarks').render({}, t293d03Matrix)
    const t293d03LowRenderer = t293d03Renderers[1]
    t293d03Assert(t293d03LowRenderer.options.antialias === false && t293d03Triangles(t293d03LowRenderer.scene) > 0 && t293d03Triangles(t293d03LowRenderer.scene) <= 10000, '低端模式可见并减半层预算')
    t293d03LowMap.emit('remove'); t293d03Assert(t293d03LowRenderer.disposed === 1, '地图销毁释放渲染器')
    const t293d03DisabledMap = t293d03Map()
    addThreeLandmarkLayer(t293d03DisabledMap, t293d03Ml, 'disabled-landmarks', { enabled: false, items: t293d03Items })
    t293d03Assert(t293d03DisabledMap.layers.size === 0, '仅显式关闭跳过图层')
    t293d03Assert([...t293d03WindowListeners.values()].every(t293d03Set => !t293d03Set.size) && !t293d03Frames.size, '移除后无事件或帧任务残留')
  } finally {
    for (const t293d03Handle of t293d03Handles) t293d03Handle.remove()
    for (const [t293d03Name, t293d03Descriptor] of t293d03Globals) { if (t293d03Descriptor) Object.defineProperty(globalThis, t293d03Name, t293d03Descriptor); else delete globalThis[t293d03Name] }
  }
  return 'T29-3D-03：城市岸线/绿地/LOD、地标预算与资源/图层生命周期通过；精细/低端面数 ' + t293d03Counts.join(', ')
}
