import { pathToFileURL } from 'node:url'

export default async function t293d06Check({ root, readFile, join }) {
  const t293d06WorldSource = await readFile(join(root, 'src/pages/supply/twin3d/WaterPlantWorld.js'), 'utf8')
  const t293d06KitSource = await readFile(join(root, 'src/components/twin3d/realistic/siteKit.js'), 'utf8')
  const t293d06Assert = (t293d06Condition, t293d06Message) => { if (!t293d06Condition) throw new Error('T29-3D-06：' + t293d06Message) }
  for (const t293d06Source of [t293d06WorldSource, t293d06KitSource]) {
    t293d06Assert(!/Math\s*\.\s*random\s*\(|TextureLoader|setTimeout\s*\(|setInterval\s*\(/.test(t293d06Source), '不得使用随机数、外部纹理或定时器')
  }
  for (const t293d06Name of ['MODEL_TYPES', 'VIEWS', 'buildFallback', 'WaterPlantWorld']) t293d06Assert(new RegExp('export (?:const|function|default class) ' + t293d06Name).test(t293d06WorldSource), '导出契约 ' + t293d06Name)
  for (const t293d06Function of ['t293d06CreateSiteGround', 't293d06CreateSiteRoads', 't293d06CreateSiteFence']) t293d06Assert(t293d06WorldSource.includes(t293d06Function + '(this.engine.lowGpu)'), '园区构建器必须接收 lowGpu')
  t293d06Assert(t293d06WorldSource.includes('loadModel(d.type, d.name, this.engine.lowGpu)'), '精细模型与加载失败兜底必须接收 lowGpu')

  const t293d06Three = await import('three')
  const t293d06KitUrl = pathToFileURL(join(root, 'src/components/twin3d/realistic/siteKit.js')).href
  const t293d06PaletteUrl = pathToFileURL(join(root, 'src/pages/wwtp/twin3d/core/palette.js')).href
  const t293d06SupfUrl = pathToFileURL(join(root, 'src/pages/supply/t29supf.js')).href
  const t293d06Kit = await import(t293d06KitUrl)
  const t293d06TextureApi = await import(pathToFileURL(join(root, 'src/components/twin3d/realistic/textures.js')).href)
  const t293d06Exports = ['buildCampusGroundAndRoads', 'buildCampusGateAndFence', 'buildInstancedTrees', 'buildBlueDosingTanks', 'buildIndustrialHall']
  t293d06Assert(Object.keys(t293d06Kit).sort().join() === [...t293d06Exports].sort().join(), 'siteKit 必须保留五个导出函数')
  // Run geometry builders without a browser or WebGL. Only Vite's glob and engine dependency are stubbed.
  const t293d06ModuleSource = t293d06WorldSource
    .replace("from 'three'", 'from ' + JSON.stringify(import.meta.resolve('three')))
    .replace("import { TwinEngine, WaterEffects } from '../../../components/twin3d'", 'const TwinEngine = class {}; const WaterEffects = {}')
    .replace("from '../../../components/twin3d/realistic/siteKit.js'", 'from ' + JSON.stringify(t293d06KitUrl))
    .replace("from '../../wwtp/twin3d/core/palette.js'", 'from ' + JSON.stringify(t293d06PaletteUrl))
    .replace("from '../t29supf.js'", 'from ' + JSON.stringify(t293d06SupfUrl))
    .replace("import.meta.glob('./models/*.js')", '({})')
    + '\nexport { release as t293d06Release }\n'
  const t293d06World = await import('data:text/javascript;base64,' + Buffer.from(t293d06ModuleSource).toString('base64'))
  const t293d06Document = Object.getOwnPropertyDescriptor(globalThis, 'document')
  const t293d06Context = new Proxy({}, { get: (t293d06Target, t293d06Key) => t293d06Key in t293d06Target ? t293d06Target[t293d06Key] : () => {} })
  Object.defineProperty(globalThis, 'document', { configurable: true, value: { createElement: () => ({ width: 128, height: 128, getContext: () => t293d06Context }) } })
  const t293d06Roots = []
  const t293d06TriangleCount = t293d06Root => {
    let t293d06Total = 0
    t293d06Root.traverse(t293d06Object => {
      if (t293d06Object.isMesh) t293d06Total += (t293d06Object.geometry.index?.count ?? t293d06Object.geometry.attributes.position.count) / 3 * (t293d06Object.isInstancedMesh ? t293d06Object.count : 1)
    })
    return t293d06Total
  }
  const t293d06Build = async t293d06LowGpu => {
    const t293d06Root = new t293d06Three.Group(), t293d06Tasks = []
    t293d06Roots.push(t293d06Root)
    const t293d06Host = {
      root: t293d06Root, units: new Map(), data: {}, plant: { name: '检查用水厂' }, disposed: false,
      engine: { lowGpu: t293d06LowGpu, mountProgressive(t293d06Input) { t293d06Tasks.push(...t293d06Input); return { cancel() {} } } },
      mountUnit(t293d06Description, t293d06Group) { t293d06Root.add(t293d06Group); this.units.set(t293d06Description.type, { group: t293d06Group }) },
      applyData() {}, fitOverview() {}, buildProcessPipes: () => new t293d06Three.Group(),
    }
    t293d06World.default.prototype.build.call(t293d06Host)
    for (const t293d06Task of t293d06Tasks) { const t293d06Group = await t293d06Task.build(); if (t293d06Group && !t293d06Group.parent) t293d06Root.add(t293d06Group) }
    return t293d06Root
  }
  const t293d06RequireMesh = (t293d06Root, t293d06Name) => {
    const t293d06Mesh = t293d06Root.getObjectByName(t293d06Name)
    t293d06Assert(t293d06Mesh?.isInstancedMesh, t293d06Name + ' 必须实例化')
    return t293d06Mesh
  }
  const t293d06Position = (t293d06Mesh, t293d06Index) => { const t293d06Matrix = new t293d06Three.Matrix4(); t293d06Mesh.getMatrixAt(t293d06Index, t293d06Matrix); return new t293d06Three.Vector3().setFromMatrixPosition(t293d06Matrix) }
  try {
    const t293d06Normal = await t293d06Build(false), t293d06Low = await t293d06Build(true)
    for (const t293d06Name of ['site-asphalt-road-network', 'site-road-curbstones', 'north-entry-zebra-crossing', 'site-masonry-wall-bays', 'site-masonry-fence-piers', 'entrance-electric-sliding-bars', 'parking-solar-modules', 'visitor-car-bodies', 'parking-wheel-stops', 'laboratory-three-dimensional-window-frames', 'laboratory-window-sunshades', 'tank-top-maintenance-platforms', 'tank-top-railing-rings', 'tank-ladder-rungs', 'tank-level-sight-glass']) t293d06RequireMesh(t293d06Normal, t293d06Name)
    for (const t293d06Name of ['laboratory-main-entry', 'guardhouse-observation-glazing', 'guardhouse-entry-barrier', 'entry-lifting-barrier-arm', 'packaged-dosing-pump-room', 'roof-hvac-unit']) t293d06Assert(t293d06Normal.getObjectByName(t293d06Name), '缺少构件 ' + t293d06Name)
    t293d06Assert(t293d06Normal.getObjectByName('electric-sliding-gate')?.userData.slidingGate === true, '伸缩门语义必须保留')
    const t293d06Piers = t293d06RequireMesh(t293d06Normal, 'site-masonry-fence-piers')
    const t293d06PierPositions = Array.from({ length: t293d06Piers.count }, (_, t293d06Index) => t293d06Position(t293d06Piers, t293d06Index))
    for (const [t293d06X, t293d06Z] of [[-158, -56], [158, -56], [-158, 54], [158, 54], [-16, -56], [16, -56]]) t293d06Assert(t293d06PierPositions.some(t293d06Point => Math.abs(t293d06Point.x - t293d06X) < .001 && Math.abs(t293d06Point.z - t293d06Z) < .001), '围墙必须在角点和入口两端闭合')
    const t293d06Walls = t293d06RequireMesh(t293d06Normal, 'site-masonry-wall-bays'), t293d06Matrix = new t293d06Three.Matrix4()
    t293d06Walls.geometry.computeBoundingBox()
    for (let t293d06Index = 0; t293d06Index < t293d06Walls.count; t293d06Index++) {
      t293d06Walls.getMatrixAt(t293d06Index, t293d06Matrix)
      const t293d06Box = t293d06Walls.geometry.boundingBox.clone().applyMatrix4(t293d06Matrix)
      if (Math.abs(t293d06Box.getCenter(new t293d06Three.Vector3()).z + 56) < .01) t293d06Assert(t293d06Box.max.x <= -16 || t293d06Box.min.x >= 16, '北侧围墙不得封堵入口')
    }
    for (const t293d06Type of t293d06World.MODEL_TYPES) {
      const t293d06Fallback = t293d06World.buildFallback(t293d06Type, '检查', { lowGpu: false }), t293d06LowFallback = t293d06World.buildFallback(t293d06Type, '检查', { lowGpu: true })
      t293d06Roots.push(t293d06Fallback, t293d06LowFallback)
      t293d06Assert(t293d06Fallback.userData.fallback && t293d06Fallback.userData.size.w === 18 && t293d06Fallback.userData.labelAnchor.isVector3, '兜底尺寸与标签锚点契约')
      t293d06Assert(t293d06Fallback.userData.roof.userData.roof && typeof t293d06Fallback.userData.updateState === 'function', '兜底屋顶与状态回调契约')
      t293d06RequireMesh(t293d06Fallback, 'basin-safety-rails')
      t293d06Fallback.userData.updateState({ status: 'fault' })
      t293d06Assert(t293d06TriangleCount(t293d06LowFallback) < t293d06TriangleCount(t293d06Fallback), t293d06Type + ' 的 lowGpu 必须减少面数')
      if (t293d06Type === 'clear_water_tank') {
        const t293d06Water = t293d06Fallback.getObjectByName('process-water-surface')
        t293d06Fallback.userData.setTankLevel(0); const t293d06Y = t293d06Water.position.y
        t293d06Fallback.userData.updateState({ tankPct: 100 }); t293d06Assert(t293d06Water.position.y > t293d06Y, '液位回调必须更新水面')
      }
      if (t293d06Type === 'intake_pump' || t293d06Type === 'coag_floc') {
        const t293d06Water = t293d06Fallback.children.find(t293d06Object => t293d06Object.name.includes('water-surface')), t293d06Before = t293d06Water.material.color.getHex()
        t293d06Fallback.userData.setTurbidity(110); t293d06Assert(t293d06Water.material.color.getHex() !== t293d06Before, '浊度回调必须更新水色')
      }
      if (t293d06Type === 'v_filter') { t293d06Assert(typeof t293d06Fallback.userData.animate === 'function', '反冲洗动画契约'); t293d06Fallback.userData.animate(1, .1, { backwash: true }) }
    }
    const t293d06KitGroups = []
    for (const t293d06LowGpu of [false, true]) {
      const t293d06Group = new t293d06Three.Group(); t293d06Roots.push(t293d06Group); t293d06KitGroups.push(t293d06Group)
      for (const t293d06Name of t293d06Exports) t293d06Group.add(t293d06Kit[t293d06Name]({ lowGpu: t293d06LowGpu }))
    }
    for (const t293d06Dimensions of [[34, 52], [31, 13]]) {
      const [t293d06Width, t293d06Depth] = t293d06Dimensions, t293d06Hall = t293d06Kit.buildIndustrialHall({ width: t293d06Width, depth: t293d06Depth, height: 8, roof: 'flat' }); t293d06Roots.push(t293d06Hall)
      const t293d06Panels = t293d06RequireMesh(t293d06Hall, 'roof-solar-array')
      for (let t293d06Index = 0; t293d06Index < t293d06Panels.count; t293d06Index++) { const t293d06Point = t293d06Position(t293d06Panels, t293d06Index); t293d06Assert(Math.abs(t293d06Point.x) + 1.7 < t293d06Width / 2 && Math.abs(t293d06Point.z) + 1.1 < t293d06Depth / 2, '光伏阵列必须位于屋顶内') }
    }
    const t293d06WorldTriangles = t293d06TriangleCount(t293d06Normal), t293d06LowTriangles = t293d06TriangleCount(t293d06Low)
    const t293d06KitTriangles = t293d06TriangleCount(t293d06KitGroups[0])
    // Credit only known original geometry, excluding all other original site details:
    // world: 46*(28+80) trees + 5540 fallback triangles + 1704 fences + 832 dosing;
    // kit: 36*(32+80) trees + 56*80 shrubs. This is a conservative net addition bound.
    const t293d06WorldDelta = t293d06WorldTriangles - 13044, t293d06KitDelta = t293d06KitTriangles - 8512
    t293d06Assert(t293d06WorldDelta <= 20000 && t293d06KitDelta <= 20000, '两文件新增面数超预算：' + t293d06WorldDelta + '/' + t293d06KitDelta)
    t293d06Assert(t293d06LowTriangles < t293d06WorldTriangles * .65, '园区低性能模式面数必须下降 35% 以上')
    t293d06Assert(t293d06TriangleCount(t293d06KitGroups[1]) < t293d06KitTriangles * .65, '组件库低性能模式面数必须下降 35% 以上')
    const t293d06All = new t293d06Three.Group(); t293d06All.add(...t293d06Roots)
    const t293d06Resources = new Set(), t293d06Disposed = new Map()
    t293d06All.traverse(t293d06Object => {
      if (t293d06Object.isInstancedMesh) t293d06Resources.add(t293d06Object)
      if (t293d06Object.geometry) { t293d06Resources.add(t293d06Object.geometry); t293d06Assert([...t293d06Object.geometry.attributes.position.array].every(Number.isFinite), '几何顶点必须有限') }
      if (t293d06Object.isInstancedMesh) t293d06Assert([...t293d06Object.instanceMatrix.array].every(Number.isFinite), '实例矩阵必须有限')
      for (const t293d06Material of Array.isArray(t293d06Object.material) ? t293d06Object.material : [t293d06Object.material]) {
        if (!t293d06Material) continue
        t293d06Resources.add(t293d06Material)
        for (const t293d06Value of Object.values(t293d06Material)) if (t293d06Value?.isTexture) t293d06Resources.add(t293d06Value)
      }
    })
    for (const t293d06Resource of t293d06Resources) t293d06Resource.addEventListener('dispose', () => t293d06Disposed.set(t293d06Resource, (t293d06Disposed.get(t293d06Resource) || 0) + 1))
    t293d06World.t293d06Release(t293d06All); t293d06Roots.length = 0
    for (const t293d06Resource of t293d06Resources) t293d06Assert(t293d06Disposed.get(t293d06Resource) === 1, '几何、材质、纹理和实例缓冲应各释放一次')
    return 'T29-3D-06：构件/闭环围墙/状态/资源释放通过；园区面数 ' + t293d06WorldTriangles + '→' + t293d06LowTriangles + '；新增保守上界 world=' + t293d06WorldDelta + '，kit=' + t293d06KitDelta
  } finally {
    for (const t293d06Root of t293d06Roots) t293d06World.t293d06Release(t293d06Root)
    t293d06TextureApi.disposeRealisticTextures()
    if (t293d06Document) Object.defineProperty(globalThis, 'document', t293d06Document)
    else delete globalThis.document
  }
}
