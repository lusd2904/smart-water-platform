export default async ({ root, readFile, join }) => {
  const scene = await readFile(join(root, 'src/pages/drainage/net3d/UndergroundNetScene.js'), 'utf8')
  const view = await readFile(join(root, 'src/pages/drainage/net3d/UndergroundNet3D.jsx'), 'utf8')
  const requireMatch = (source, pattern, label) => {
    if (!pattern.test(source)) throw new Error('T29-3D-05 不变量失败：' + label)
  }

  for (const [name, pattern] of [
    ['robustBounds', /export function robustBounds\s*\(/],
    ['createUndergroundNetViews', /export function createUndergroundNetViews\s*\(/],
    ['createUndergroundNetScene', /export function createUndergroundNetScene\s*\(/],
    ['四档像素宽度契约', /PIPE_WIDTHS_PIXELS = Object\.freeze\(\[3, 5, 7, 9\]\)/],
    ['相机宽度更新节流', /CAMERA_WIDTH_UPDATE_INTERVAL_MS = 120/],
    ['低显卡管线与折线预算', /t293d05LowGpu \? MAX_PIPES \/ 2 : MAX_PIPES[\s\S]*?t293d05LowGpu \? 2 : MAX_PIPE_SEGMENTS/],
    ['确定性坡度与埋深', /t293d05PipeProfile[\s\S]*?t293d05EndElevation[\s\S]*?t293d05Slope = clamp\(/],
    ['DN 实体半径映射', /radiusOf = pipe => diameterOf\(pipe\) \/ 2000 \* t293d05PhysicalScale/],
    ['管道与承插接口实例化', /new THREE\.InstancedMesh\(pipeGeometry[\s\S]*?network-pipe-socket-bands/],
    ['大口径混凝土管座', /network-large-pipe-saddles/],
    ['井室收口与构造分层', /network-manhole-rims[\s\S]*?network-manhole-necks[\s\S]*?network-manhole-invert-channels/],
    ['防坠圈、网格、踏步及爬梯导轨', /network-manhole-safety-rings[\s\S]*?network-manhole-safety-net[\s\S]*?network-manhole-ladder-rungs[\s\S]*?network-manhole-ladder-rails/],
    ['管口穿墙套环', /network-manhole-junctions[\s\S]*?setFromUnitVectors\(t293d05SleeveAxis, t293d05Direction\)/],
    ['双联雨水箅子及入井支管', /for \(const side of \[-1, 1\]\)[\s\S]*?network-rain-inlet-branches/],
    ['车道线、人行道与路缘石', /roadWidth \/ 2 \+ \.025[\s\S]*?stripeCount = 8/],
    ['实例化街区与多层树冠', /new THREE\.InstancedMesh\(new THREE\.BoxGeometry[\s\S]*?city-surface-details[\s\S]*?new THREE\.ConeGeometry/],
    ['低显卡几何与雨量降级', /t293d05ManholeSegments = t293d05LowGpu \? 8 : 14[\s\S]*?count: t293d05LowGpu \? 96 : 320/],
  ]) requireMatch(scene, pattern, name)

  requireMatch(scene, /shaftMesh\.visible = near; coverMesh\.visible = true/, '远景井盖保留和井筒显隐契约')
  requireMatch(scene, /waterMesh\.visible = near; barMesh\.visible = near; junctions\.visible = near/, '井内水位和接头近景显隐契约')
  requireMatch(scene, /const onCameraChange = \(\) => \{ updateManholeEmphasis\(\); scheduleScreenWidthUpdate\(\); scheduleLabelUpdate\(\) \}/, '相机变更回调')
  requireMatch(scene, /const screenRadiusAt =[\s\S]*?return Math\.max\(t293d05ScreenRadius, radiusOf\(pipe\)\)/, '屏幕可读性与真实管径同时保留')
  const tick = scene.slice(scene.indexOf('engine?.setTick?.('), scene.indexOf('const raycaster'))
  if (/new THREE\.[A-Za-z]+Material|\.clone\(\)/.test(tick)) throw new Error('T29-3D-05 不变量失败：运行时 tick 不得新建或克隆材质')
  if (/Math\s*\.\s*random\s*\(|(?:TextureLoader|GLTFLoader|ImageLoader)/.test(scene)) throw new Error('T29-3D-05 不变量失败：场景不得使用随机数或外部资源加载器')

  requireMatch(view, /按 DN 分级 · 近景展开井室、流槽与防坠圈/, '图例解释实体管径与近景井室')
  requireMatch(view, /aria-label="切换道路、街区与行道树地表参考"/, '地表开关辅助提示')
  const THREE = await import('three')
  const { createUndergroundNetScene } = await import('../../src/pages/drainage/net3d/UndergroundNetScene.js')
  const t293d05Build = async (lowGpu, lines, manholes = []) => {
    const t293d05Root = new THREE.Scene()
    const t293d05Engine = {
      root: t293d05Root, scene: t293d05Root, lowGpu,
      camera: new THREE.PerspectiveCamera(32, 16 / 9, .2, 1000), host: { clientWidth: 1280, clientHeight: 720 },
      controls: { target: new THREE.Vector3(), addEventListener() {}, removeEventListener() {} },
      renderer: { info: { programs: [] }, getRenderTarget: () => null, render() {}, domElement: { addEventListener() {}, removeEventListener() {} } },
      mountProgressive(tasks, options) {
        this.loading = Promise.resolve().then(async () => { for (const task of tasks) await task.build(); await options.onDone?.() })
        return { cancel() {} }
      },
    }
    t293d05Engine.camera.position.set(0, 160, 260); t293d05Engine.camera.lookAt(0, 0, 0); t293d05Engine.camera.updateMatrixWorld(true)
    const t293d05Scene = createUndergroundNetScene(t293d05Engine, { lines, manholes })
    await t293d05Engine.loading
    return t293d05Scene
  }
  const t293d05Assert = (condition, message) => { if (!condition) throw new Error('T29-3D-05：' + message) }
  const t293d05Mesh = (scene, name) => scene.root.getObjectByName(name)
  const t293d05Fixtures = [
    { id: 'design-depth', kind: 'WS', diameter: 150, startDepth: 2, endDepth: 4, coords: [[121, 31], [121.001, 31]] },
    { id: 'reverse-grade', kind: 'YS', diameter: 2400, startElevation: 10, endElevation: 11, coords: [[121, 31.001], [121.001, 31.001]] },
    { id: 'siphon', kind: 'WS', diameter: 600, coords: [[121, 31.002, 10], [121.0005, 31.0022, 9], [121.001, 31.002, 10]] },
    { id: 'fallback-grade', kind: 'YS', diameter: 450, coords: [[121, 31.003], [121.001, 31.003]] },
  ]
  const t293d05DetailScene = await t293d05Build(false, t293d05Fixtures)
  try {
    const t293d05Entries = t293d05DetailScene.pipeEntries
    const t293d05Depth = t293d05Entries.find(entry => entry.pipe.id === 'design-depth')
    const t293d05Reverse = t293d05Entries.find(entry => entry.pipe.id === 'reverse-grade')
    const t293d05Fallback = t293d05Entries.find(entry => entry.pipe.id === 'fallback-grade')
    const t293d05Siphon = t293d05Entries.filter(entry => entry.pipe.id === 'siphon')
    t293d05Assert(t293d05Depth.a.y === -2 && t293d05Depth.b.y === -4, '设计埋深必须分别进入管段两端')
    t293d05Assert(t293d05Reverse.b.y > t293d05Reverse.a.y, '逆坡高程必须保留')
    t293d05Assert(t293d05Siphon.length === 2 && t293d05Siphon[0].b.y < t293d05Siphon[0].a.y && t293d05Siphon[1].b.y > t293d05Siphon[1].a.y, '坐标高程应保留倒虹吸中间低点')
    t293d05Assert(t293d05Fallback.b.y < t293d05Fallback.a.y && t293d05Fallback.pipe.t293d05ProfileSource === 'estimated', '缺高程时应采用确定性示意坡降并标记来源')
    t293d05Assert(t293d05Reverse.radius > t293d05Depth.radius, 'DN2400 的实体半径必须大于 DN150')
    for (const name of ['network-pipe-socket-bands', 'network-large-pipe-saddles', 'network-manhole-rims', 'network-manhole-necks', 'network-manhole-invert-channels', 'network-manhole-safety-rings', 'network-manhole-safety-net', 'network-manhole-ladder-rails']) t293d05Assert(t293d05Mesh(t293d05DetailScene, name)?.isInstancedMesh, name + ' 必须实例化')
    t293d05Assert(t293d05Mesh(t293d05DetailScene, 'network-manhole-near-details').visible === false, '远景隐藏新增井室细部')
  } finally { t293d05DetailScene.dispose() }

  const t293d05Lines = Array.from({ length: 420 }, (_, index) => {
    const x = 121 + index % 21 * .0001, y = 31 + Math.floor(index / 21) * .0001
    return { id: 'budget-' + index, kind: index % 2 ? 'WS' : 'YS', diameter: 800, coords: Array.from({ length: 7 }, (_, n) => [x + n * .00001, y + Math.sin(n * .8) * .000008]) }
  })
  const t293d05Holes = t293d05Lines.slice(0, 120).map((line, index) => ({ id: index, kind: line.kind, lng: line.coords[0][0], lat: line.coords[0][1] }))
  const t293d05Normal = await t293d05Build(false, t293d05Lines, t293d05Holes)
  const t293d05Low = await t293d05Build(true, t293d05Lines, t293d05Holes)
  const t293d05Triangles = mesh => (mesh.geometry.index?.count ?? mesh.geometry.attributes.position.count) / 3 * (mesh.isInstancedMesh ? mesh.count : 1)
  const t293d05TotalTriangles = scene => { let total = 0; scene.root.traverse(mesh => { if (mesh.isMesh) total += t293d05Triangles(mesh) }); return total }
  try {
    t293d05Assert(new Set(t293d05Normal.pipeEntries.map(entry => entry.pipe.id)).size === 380, '常规模式保持 380 条管线预算')
    t293d05Assert(new Set(t293d05Low.pipeEntries.map(entry => entry.pipe.id)).size === 190 && t293d05Low.pipeEntries.length <= 380, '低性能模式减半管线并限制折线分段')
    t293d05Assert(t293d05TotalTriangles(t293d05Low) < t293d05TotalTriangles(t293d05Normal) * .6, '低性能模式三角形应再降 40% 以上')
    const t293d05AddedNames = new Set(['city-surface-details', 'city-street-tree-canopies', 'network-pipe-socket-bands', 'network-large-pipe-saddles', 'network-manhole-rims', 'network-manhole-necks', 'network-manhole-invert-channels', 'network-manhole-safety-rings', 'network-manhole-safety-net', 'network-manhole-ladder-rails'])
    let t293d05Delta = 0
    t293d05Normal.root.traverse(mesh => { if (mesh.isMesh && t293d05AddedNames.has(mesh.name)) t293d05Delta += t293d05Triangles(mesh) })
    // The old junction torus had 7 * 12 * 2 triangles; credit only this known reduction.
    const t293d05Junctions = t293d05Mesh(t293d05Normal, 'network-manhole-junctions')
    t293d05Delta += t293d05Triangles(t293d05Junctions) - 168 * t293d05Junctions.count
    // New two-leg inlet branches add one cylinder per old inlet; count all new surface triangles above conservatively.
    t293d05Delta += t293d05Triangles(t293d05Mesh(t293d05Normal, 'network-rain-inlet-branches')) / 2
    t293d05Assert(t293d05Delta <= 20000, '最满实例预算下保守新增面数 ' + t293d05Delta + ' 超过 20000')
    return 'T29-3D-05：构造/设计高程/逆坡/倒虹吸/低性能预算通过；新增面数保守上界 ' + t293d05Delta
  } finally { t293d05Normal.dispose(); t293d05Low.dispose() }
}
