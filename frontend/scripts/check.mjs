import { readdir, readFile, stat } from 'node:fs/promises'
import { dirname, extname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkPump3d } from '../src/pages/drainage/pump3d/pump3d.check.mjs'

const root = fileURLToPath(new URL('../', import.meta.url))
const errors = []
const coreAllowed = new Set([
  'src/components/ui-chart.jsx',
  'src/pages/drainage/dispatch/BottomBar.jsx',
  'src/pages/cockpit/Project.jsx',
])

function fail(file, message, text = '', offset = 0) {
  const line = text ? ':' + ((text.slice(0, offset).match(/\n/g)?.length ?? 0) + 1) : ''
  // 只报告位置与规则，不输出可能包含凭据的原始代码。
  errors.push(relative(root, file) + line + '：' + message)
}

async function filesUnder(dir) {
  const files = []
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name)
    if (entry.isDirectory()) files.push(...await filesUnder(path))
    else if (entry.isFile()) files.push(path)
  }
  return files.sort()
}

async function checkSource() {
  const files = (await filesUnder(join(root, 'src'))).filter(file => ['.js', '.jsx', '.css'].includes(extname(file)))
  if (!files.length) throw new Error('src/ 下没有可检查的源文件')
  for (const file of files) {
    const text = await readFile(file, 'utf8')
    const rules = [
      [/\bconsole\s*\.\s*log\s*\(/g, '禁止提交 console.log 调试输出'],
      [/-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----/g, '发现私钥特征'],
      // 检查非空字面量赋值；空表单值及运行时变量引用不属于硬编码凭据。
      [/\b[\w$]*(?:password|passwd|pwd|secret|api[_-]?key|access[_-]?token|auth[_-]?token|token)\b["']?\s*[:=]\s*(["'\x60])([^"'\x60\r\n]+)\1/gi, '发现疑似硬编码口令或访问凭据'],
      [/\b(?:mysql|postgres(?:ql)?|mongodb(?:\+srv)?):\/\/[^\s/:]+:[^\s/@]+@/gi, '发现包含凭据的连接地址'],
      [/\b(?:AKIA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{20,}|sk-(?:proj-)?[A-Za-z0-9_-]{20,})\b/g, '发现疑似访问密钥'],
    ]
    for (const [pattern, message] of rules) {
      for (const match of text.matchAll(pattern)) {
        // 模板插值来自运行时，不将其误报为固定口令。
        if (match[2]?.includes('$' + '{')) continue
        fail(file, message, text, match.index)
      }
    }
    // 同时覆盖静态导入、再导出、动态导入与 require，防止绕过入口规则。
    const imports = /\b(?:from\s*|import\s*(?:\(\s*)?|require\s*\(\s*)(["'])((?:echarts)(?:\/[^"']*)?)\1/g
    for (const match of text.matchAll(imports)) {
      const name = match[2]
      if (name === 'echarts' || name.startsWith('echarts/dist/') || name === 'echarts/index.js') {
        fail(file, '禁止全量引入 echarts，请使用按需模块', text, match.index)
      } else if (/^echarts\/core(?:\.js)?$/.test(name) && !coreAllowed.has(relative(root, file))) {
        fail(file, 'echarts/core 只允许由指定的三个图表模块引入', text, match.index)
      }
    }
  }
  await import('../src/pages/drainage/net3d/check-underground-net3d.mjs')
  return '已检查 ' + files.length + ' 个源文件；' + await checkPump3d() + '；' + await checkT26Fix9() + '；' + await checkT26Fix13() + '；' + await checkT26Fix13b() + '；' + await checkT26Fix13c() + '；' + await checkT26Fix13d() + '；' + await checkT26Fix13e() + '；' + await checkT26Fix13f() + '；' + await checkT26Fix13g() + '；' + await checkT26Fix12() + '；' + await checkT26Fix12d() + '；' + await checkT26Fix12e() + '；' + await checkT26Fix12f() + '；' + await checkT26Fix7BD() + '；' + await checkT26Fix13h() + '；' + await checkT26Fix16e() + '；' + await checkT26Fix17a() + '；' + await checkT26Fix15b() + '；' + await checkT26Fix14a() + '；' + await checkT26Fix17b() + '；' + await checkT26Fix17f() + '；' + await checkT26Fix18b() + '；' + await checkT26Fix16c() + '；' + await checkT26Fix17d() + '；' + await checkT26Fix17e() + '；' + await checkT26Fix17c() + '；' + await checkT26Fix13i() + '；' + await checkT26Fix17g() + '；' + await checkT26Fix16d() + '；' + await checkT26Fix18a() + '；' + await checkT26Fix16a() + '；' + await runT29Checks()
}

async function checkT26Fix9() {
  const read = path => readFile(join(root, path), 'utf8')
  const [engine, loader, canvas, rural, safety, city, outfall, underpass, reservoir, levee, dma, quality, source] = await Promise.all([
    'src/components/twin3d/TwinEngine.js', 'src/components/twin3d/asyncLoader.js', 'src/components/twin3d/TwinCanvas.jsx',
    'src/pages/rural/Rural.jsx', 'src/pages/hydro/safety3d/DamSafety3D.jsx', 'src/pages/cockpit/city3d/CitySandtable3D.jsx',
    'src/pages/drainage/flood3d/OutfallRiver3D.jsx', 'src/pages/drainage/flood3d/UnderpassFlood3D.jsx',
    'src/pages/hydro/dam3d/ReservoirDamWorld.js', 'src/pages/hydro/levee3d/Levee3D.jsx',
    'src/pages/supply/dma3d/DmaPipeWorld.js', 'src/pages/supply/quality3d/QualityChain3D.jsx', 'src/pages/supply/Source.jsx',
  ].map(read))
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-9 不变量失败：' + label) }
  requireMatch(engine, /this\.sun\.shadow\.mapSize\.set\(1024, 1024\)/, '阴影尺寸上限')
  requireMatch(engine, /renderer\.shadowMap\.autoUpdate = false/, '静态阴影按需更新')
  requireMatch(engine, /Math\.min\(this\._devicePixelRatio, 1\.25\)/, '均衡像素比上限')
  requireMatch(engine, /Math\.min\(this\._devicePixelRatio, 1\.75\)/, '高清像素比上限')
  requireMatch(engine, /_pauseReasons = new Set\(\)/, '暂停原因集合')
  requireMatch(engine, /_frame == null && !document\.hidden && !this\._paused/, '暂停时不重复排帧')
  requireMatch(engine, /intersectionRect\.width > 0 && entry\.intersectionRect\.height > 0/, '视口交集面积检测')
  requireMatch(engine, /compileAsync\(warmScene, this\.camera\)/, '渐进着色器预热')
  requireMatch(engine, /const previous = new Set\(root\.children\)[\s\S]*const additions = root\.children\.filter/, '按新增顶层对象识别渐进挂载')
  requireMatch(engine, /_applyMountedState\(additions\)[\s\S]*prepareMaterials\(child, item\.name\)/, '保留新增对象子树状态与材质预热')
  requireMatch(engine, /if \(!this\.lowGpu\) this\._createEnvironment\(\)/, '装配前确定硬件环境贴图')
  requireMatch(engine, /if \(this\.disposed \|\| this\.lowGpu \|\| this\.scene\.environment\) return/, '软件渲染稳定使用无环境贴图变体')
  requireMatch(engine, /const room = new RoomEnvironment\(\), cube = new THREE\.WebGLCubeRenderTarget\(128/, '硬件环境贴图保持现有分辨率')
  requireMatch(engine, /this\.lowGpu && !await this\._waitForLowGpuCompileSlot\(\)/, '软件渲染每帧限制一个着色器预热')
  requireMatch(engine, /requestAnimationFrame\(\(\) => \{[\s\S]*onDone\?\.\(\); this\.markActive\(\)/, '装配完成回调拆帧')
  requireMatch(engine, /get\('debug3d'\) !== '1'[\s\S]*window\.__tw3dTimings/, '按 URL 参数开启三维计时')
  requireMatch(engine, /renderDuration > 50[\s\S]*programDelta/, '慢帧与程序数量变化计时')
  requireMatch(loader, /deferFirst\) await frame\(\)/, '先提交首帧再装配')
  requireMatch(loader, /Math\.min\(12, Math\.max\(1, options\.batchMs \?\? 10\)\)/, '装配时间片上限')
  requireMatch(canvas, /pause\('intro'\).*resume\('intro'\)/, 'FEAT-1 独立暂停来源')
  requireMatch(rural, /if \(stageMode === '3d'\) return <div className="rr-3d-stage"/, '农污站独立三维舞台')
  requireMatch(safety, /const modelParts = damParts\(gate, pressureObjects\)/, '大坝构件延后到分段任务')
  for (const [name, source] of [['城市沙盘', city], ['排口', outfall], ['立交', underpass], ['水库', reservoir], ['堤防', levee], ['DMA', dma], ['水质链', quality]]) {
    requireMatch(source, /mountProgressive\(/, name + '渐进挂载')
  }
  requireMatch(source, /const \[plantView, setPlantView\] = useState\('2d'\)/, '水源页默认不启动水厂三维场景')
  return 'T26-FIX-10：稳定环境变体、增量装配、调试计时与 FIX-9 公共约束检查通过'
}

async function checkT26Fix13() {
  const read = path => readFile(join(root, path), 'utf8')
  const [dispatch, levee, hazards, reservoir, world, damCss] = await Promise.all([
    'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx',
    'src/pages/hydro/levee3d/Levee3D.jsx',
    'src/pages/hydro/levee3d/hyd_seepage_hazard.js',
    'src/pages/hydro/dam3d/ReservoirDam3D.jsx',
    'src/pages/hydro/dam3d/ReservoirDamWorld.js',
    'src/pages/hydro/dam3d/dam3d.css',
  ].map(read))
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-13 不变量失败：' + label) }
  requireMatch(dispatch, /function applyLowGpuRenderBudget\(engine, maxPixels = 900_000\)/, '调度软件渲染像素上限')
  requireMatch(dispatch, /setTick\([\s\S]*?continuous: !engine\.lowGpu/, '调度低显卡按需渲染')
  requireMatch(dispatch, /LOW_GPU_FRAME_MS = 1000 \/ 12/, '调度动画最高 12 帧每秒')
  requireMatch(dispatch, /engine\.lowGpu \? 24 : 72/, '调度 CSO 粒子降量')
  requireMatch(levee, /function applyLowGpuRenderBudget\(engine, maxPixels = 850_000\)/, '堤防软件渲染像素上限')
  requireMatch(levee, /setTick\([\s\S]*?continuous: !engine\.lowGpu/, '堤防低显卡按需渲染')
  requireMatch(levee, /count: engine\.lowGpu \? 36 : 340/, '堤防天气粒子降量')
  if (/const riverFx = WaterEffects\.createWaterSurface/.test(levee)) throw new Error('T26-FIX-13 不变量失败：堤防不可重复创建河面')
  requireMatch(hazards, /lowGpu \? 32 : 52[\s\S]*?lowGpu \? 22 : 36/, '堤防渗流表面网格降量')
  requireMatch(hazards, /count = lowGpu \? 32 : 96/, '堤防渗流粒子降量')
  requireMatch(reservoir, /maxPixels = 1_000_000/, '水库软件渲染像素上限')
  requireMatch(reservoir, /dam3-right-rail" data-blockers=""/, '水库投影标牌避开右侧面板')
  requireMatch(world, /count: this\.engine\.lowGpu \? 36 : 360/, '水库天气粒子降量')
  requireMatch(world, /count: this\.engine\.lowGpu \? 48 : 130/, '水库泄洪粒子降量')
  requireMatch(world, /setTick\([\s\S]*?continuous: !this\.engine\.lowGpu/, '水库低显卡按需渲染')
  requireMatch(world, /LOW_GPU_FRAME_MS = 1000 \/ 12/, '水库动画最高 12 帧每秒')
  requireMatch(world, /reservoir-placeholder-build/, '水库首开占位场景分段计时')
  requireMatch(damCss, /\.dam3-canvas \.tw3-hover \{ right: 520px; \}/, '水库悬浮信息避开右侧栏')
  return 'T26-FIX-13：软件渲染预算、低频动画、粒子减量与水库标牌避让检查通过'
}

async function checkT26Fix13b() {
  const read = path => readFile(join(root, path), 'utf8')
  const [dispatch, levee, world, gate, engine] = await Promise.all([
    'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx',
    'src/pages/hydro/levee3d/Levee3D.jsx',
    'src/pages/hydro/dam3d/ReservoirDamWorld.js',
    'src/pages/hydro/dam3d/models/hyd_gate_discharge.js',
    'src/components/twin3d/TwinEngine.js',
  ].map(read))
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-13b 不变量失败：' + label) }
  for (const [name, source] of [['调度', dispatch], ['堤防', levee], ['水库', world]]) {
    requireMatch(source, /LOW_GPU_PROGRAM_BUDGET = 1/, name + '每个程序变体每片最多新增一个程序')
    requireMatch(source, /function lowGpuMaterial\(source, engine[\s\S]*?new THREE\.MeshLambertMaterial\([\s\S]*?vertexColors: true[\s\S]*?transparent, opacity, depthWrite, side/, name + '共享低显卡 Lambert 物料特征')
    requireMatch(source, /const key = \[sourceColor\.getHex\(\), emissive\.getHex\(\), emissiveIntensity, opacity, transparent, depthWrite, sideKey, map(?:\.|\?\.)uuid(?: \|\| '')?\]/, name + '完整材质键保留源渲染属性并允许无贴图')
    requireMatch(source, /const cache = engine\.__[A-Za-z]+LowGpuMaterials \|\|= new Map\(\)/, name + '材质缓存跨对象共享')
    requireMatch(source, /if \(!engine\.lowGpu \|\| !root\) return root/, name + '只在低显卡路径规范化材质')
    requireMatch(source, /window\.setTimeout\(resolve, 0\)/, name + '装配任务间宏任务让出')
    requireMatch(source, /mountProgressive\([\s\S]*?onePerFrame: true/, name + '按帧渐进装配')
    requireMatch(source, /if \(input\.version === lastVersion/, name + '线与粒子仅在源几何变化时同步')
  }
  requireMatch(dispatch, /engine\.mountProgressive\(tasks, \{ onePerFrame: true/, '调度场景接入渐进装配')
  requireMatch(dispatch, /async function prepareLowGpuProgramVariants\([\s\S]*?engine\.renderer\.render\(engine\.scene, engine\.camera\)/, '调度场景独立使用真实渲染预热程序')
  requireMatch(levee, /async function prepareLowGpuProgramVariants\([\s\S]*?engine\.renderer\.render\(engine\.scene, engine\.camera\)/, '堤防场景独立预热真实剖切材质')
  requireMatch(world, /export async function prepareReservoirLowGpuPrograms\([\s\S]*?engine\.renderer\.render\(engine\.scene, engine\.camera\)/, '水库场景独立预热真实剖切材质')
  for (const [name, source] of [['调度', dispatch], ['堤防', levee], ['水库', world]]) {
    const start = Math.max(source.indexOf('async function prepareLowGpuProgramVariants'), source.indexOf('export async function prepareReservoirLowGpuPrograms'))
    const warmup = source.slice(start, source.indexOf('function createSceneLoader', start))
    if (/prepareMaterials|compileAsync|\.compile\s*\(/.test(warmup)) throw new Error('T26-FIX-13b 不变量失败：' + name + '预热不得依赖 TwinEngine.prepareMaterials 或 compile')
  }
  requireMatch(gate, /const lowGpu = !!opts\.lowGpu[\s\S]*?lowGpu \? new THREE\.Points[\s\S]*?: new THREE\.InstancedMesh/, '水库低显卡粒子使用统一网格路径且硬件路径保留实例质量')
  requireMatch(engine, /for \(let offset = 0; offset < samples\.length; offset \+= 1\)[\s\S]*?this\.lowGpu && !await this\._waitForLowGpuCompileSlot\(\)[\s\S]*?await new Promise\(resolve => this\.lowGpu \? setTimeout\(resolve, 0\) : requestAnimationFrame\(resolve\)\)/, '每个着色器程序独立预热并让出主线程')
  return 'T26-FIX-13b：低显卡材质预算、剖切预热、宏任务让出与渐进装配检查通过'
}

async function checkT26Fix13c() {
  const read = path => readFile(join(root, path), 'utf8')
  const [dispatch, levee, hazards, world, reservoir, terrain, spillway, gate] = await Promise.all([
    'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx',
    'src/pages/hydro/levee3d/Levee3D.jsx',
    'src/pages/hydro/levee3d/hyd_seepage_hazard.js',
    'src/pages/hydro/dam3d/ReservoirDamWorld.js',
    'src/pages/hydro/dam3d/ReservoirDam3D.jsx',
    'src/pages/hydro/dam3d/models/hyd_terrain_lake.js',
    'src/pages/hydro/dam3d/models/hyd_dam_spillway.js',
    'src/pages/hydro/dam3d/models/hyd_gate_discharge.js',
  ].map(read))
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-13c 不变量失败：' + label) }
  requireMatch(dispatch, /useCallback\(engine => \{[\s\S]*?\}, \[\]\)/, '调度引擎只创建一次')
  if (/key=\{sceneKey\}|sceneKey/.test(dispatch)) throw new Error('T26-FIX-13c 不变量失败：调度实时数据不得触发整场景重建')
  requireMatch(dispatch, /const updateNode = \(node, item\)[\s\S]*?positions\.setY\(/, '调度指标只原地更新节点几何')
  requireMatch(dispatch, /const syncData = currentRecords[\s\S]*?updateNode\(node, item\)[\s\S]*?refreshLabels\(false\)/, '调度数据同步复用节点并刷新标签')
  requireMatch(dispatch, /const tasks = \[\{ name: '场景底座'[\s\S]*?name: '厂区渠道'[\s\S]*?name: '河面'/, '调度底座与河面拆为独立渐进任务')
  if ((dispatch.match(/\.mountProgressive\(/g) || []).length !== 1) throw new Error('T26-FIX-13c 不变量失败：调度稳态不得重复触发渐进挂载')
  for (const [name, source] of [['调度', dispatch], ['堤防', levee], ['水库', world]]) {
    requireMatch(source, /const variantKey = \[[\s\S]*?map(?:\.|\?\.)uuid(?: \|\| '')?\]/, name + '不同顶点颜色共享同一着色器物料')
    requireMatch(source, /const baseColors = Float32Array\.from\(colorAttribute\.array\)[\s\S]*?previousColor\?\.equals\(source\.color\)/, name + '顶点颜色只在源颜色变化时更新')
  }
  requireMatch(hazards, /lastSurfaceState[\s\S]*?if \(surfaceState === lastSurfaceState\) return/, '堤防静止时不重复重算法向量')
  requireMatch(terrain, /rowsPerSlice = 4[\s\S]*?await yieldLowGpuSlice\(\)/, '水库 DEM 按短片段让出主线程')
  requireMatch(terrain, /row % 6 === 5\) await yieldLowGpuSlice\(\)/, '水库水面床高按短片段让出主线程')
  requireMatch(terrain, /position\.array\.set\(nextGeometry\.attributes\.position\.array\); position\.needsUpdate = true/, '水库水位线原地更新几何')
  requireMatch(spillway, /buildPartsSliced[\s\S]*?start \+= 16[\s\S]*?await yieldLowGpuSlice\(\)/, '水库溢洪道按几何批次让出主线程')
  requireMatch(gate, /buildPartsSliced[\s\S]*?start \+= 16[\s\S]*?await yieldLowGpuSlice\(\)/, '水库闸门按几何批次让出主线程')
  requireMatch(world, /instance = await api\.build[\s\S]*?await mod\.build/, '水库渐进任务等待分片模型构建')
  requireMatch(world, /this\.root\.visible = true[\s\S]*?const startDetails = \(\) => \{[\s\S]*?prepareReservoirLowGpuPrograms\(this\.engine, this\.root, this\.diagnostics, 'reservoir-placeholder', 1\)[\s\S]*?scheduleReservoirIdle\(startDetails\)/, '水库占位先显形，再于空闲期预热单个代表变体')
  requireMatch(world, /const prewarmAdded = async[\s\S]*?finally \{[\s\S]*?object\.visible = true[\s\S]*?engine\.resume\('reservoir-detail-prewarm'\)[\s\S]*?onMounted: prewarmAdded/, '水库真实模型预热结束后显形')
  return 'T26-FIX-13c：稳态原地更新、低显卡材质/程序复用与水库构建切片检查通过'
}

async function checkT26Fix13d() {
  const read = path => readFile(join(root, path), 'utf8')
  const [dispatch, levee, hazards, world] = await Promise.all([
    'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx',
    'src/pages/hydro/levee3d/Levee3D.jsx',
    'src/pages/hydro/levee3d/hyd_seepage_hazard.js',
    'src/pages/hydro/dam3d/ReservoirDamWorld.js',
  ].map(read))
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-13d 不变量失败：' + label) }
  const stripComments = text => text.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1')
  for (const [name, source] of [['调度', dispatch], ['堤防', levee], ['水库', world]]) {
    const active = stripComments(source)
    if (/\bWebGLRenderTarget\b/.test(active)) throw new Error('T26-FIX-13d 不变量失败：' + name + '预热不得创建 WebGLRenderTarget')
    if (/\brenderer\s*\.\s*setRenderTarget\s*\(/.test(active) || /\bObject\.setPrototypeOf\s*\(/.test(active)) throw new Error('T26-FIX-13d 不变量失败：' + name + '预热不得改变渲染目标或对象原型')
    if (/\brenderer\s*\.\s*compileAsync\s*\(/.test(active)) throw new Error('T26-FIX-13d 不变量失败：' + name + '不得依赖 compileAsync 链接')
    requireMatch(active, /engine\.renderer\.render\(engine\.scene, engine\.camera\)[\s\S]*?program\.getUniforms\(\)/, name + '真实渲染后链接新增 WebGLProgram')
    requireMatch(active, /cacheKey: program\.cacheKey[\s\S]*?linkDurationMs:/, name + '记录程序 cacheKey 与链接耗时')
    requireMatch(active, /getRenderTarget\?\.\(\) !== null[\s\S]*?programWarmupSkipped/, name + '非默认渲染目标安全跳过预热')
    requireMatch(active, /setScissorTest\(true\)[\s\S]*?setScissor\(0, 0, 1, 1\)[\s\S]*?setViewport\(0, 0, 1, 1\)[\s\S]*?setScissorTest\(scissorTest\)[\s\S]*?setViewport\(viewport\./, name + '预热使用并恢复 1×1 绘制区域')
    requireMatch(active, /window\.setTimeout\(resolve, 0\)/, name + '变体之间让出宏任务')
    requireMatch(active, /engine\.__lowGpuProgramVariants/, name + '已预热变体直接跳过')
    requireMatch(active, /prepareCalls: diagnostics\.prepareCalls[\s\S]*?inPlaceUpdates: diagnostics\.inPlaceUpdates/, name + '记录准备调用与原地更新计数')
  }
  const dispatchRefresh = dispatch.slice(dispatch.indexOf('const syncData = currentRecords'), dispatch.indexOf('engine.camera.position.set(20, 16, 24)', dispatch.indexOf('const syncData = currentRecords')))
  if (/prepareMaterials|mountProgressive/.test(dispatchRefresh)) throw new Error('T26-FIX-13d 不变量失败：调度数据刷新不得重复准备或挂载')
  const leveeRefreshStart = levee.indexOf('const engine = engineRef.current', levee.indexOf('  useEffect(() => {', levee.indexOf('const syncEngine')))
  const leveeRefreshEnd = levee.indexOf('  useEffect(() => { engineRef.current?.setShellOpacity(shellAlpha)', leveeRefreshStart)
  const leveeRefresh = levee.slice(leveeRefreshStart, leveeRefreshEnd)
  if (/buildHazards\s*\(|prepareMaterials|mountProgressive/.test(leveeRefresh)) throw new Error('T26-FIX-13d 不变量失败：堤防数据刷新必须更新已建对象')
  const worldRefresh = world.slice(world.indexOf('  setProps(props)'), world.indexOf('  syncState()'))
  if (/prepareMaterials|mountProgressive|createSprayJet|createWeatherAtmosphere/.test(worldRefresh)) throw new Error('T26-FIX-13d 不变量失败：水库数据刷新不得创建或准备场景对象')
  requireMatch(hazards, /variants\.set\(kind, variant\)[\s\S]*?variant\.visible = currentKind\.includes\(kind\)/, '堤防险情通过既有对象可见性切换')
  requireMatch(world, /installDischargeSpray\(\)[\s\S]*?this\.spray\.update\(0, this\.state\?\.dischargeIntensity/, '水库泄洪喷雾在首轮装配时创建并原地更新')
  return 'T26-FIX-13d：真实渲染程序链接、默认目标预热、无重复准备与原地数据刷新检查通过'
}

async function checkT26Fix13e() {
  const read = path => readFile(join(root, path), 'utf8')
  const [dispatch, levee, world, engine] = await Promise.all([
    'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx',
    'src/pages/hydro/levee3d/Levee3D.jsx',
    'src/pages/hydro/dam3d/ReservoirDamWorld.js',
    'src/components/twin3d/TwinEngine.js',
  ].map(read))
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-13e 不变量失败：' + label) }
  const engineKeyStart = engine.indexOf('  _programVariantKey(object, material')
  const engineKeyEnd = engine.indexOf('\n  _createWarmScene', engineKeyStart)
  const engineKey = engine.slice(engineKeyStart, engineKeyEnd)
  if (engineKeyStart < 0 || engineKeyEnd < 0) throw new Error('T26-FIX-13e 不变量失败：TwinEngine shader 键边界缺失')
  for (const [label, pattern] of [
    ['材质类型', /material\.type/], ['实例化', /object\.isInstancedMesh/], ['实例颜色', /object\.instanceColor/],
    ['裁剪数量', /material\.clippingPlanes\?\.length/], ['透明状态', /material\.transparent/], ['材质面', /material\.side/],
    ['单次透明绘制', /material\.forceSinglePass/], ['顶点颜色', /material\.vertexColors/], ['雾效', /material\.fog/], ['贴图映射', /mapFlags[\s\S]*?material\[key\]/],
  ]) requireMatch(engineKey, pattern, 'TwinEngine 变体键仍包含' + label)
  for (const [name, source] of [['调度', dispatch], ['堤防', levee], ['水库', world]]) {
    const active = source.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1')
    const key = active.slice(active.indexOf('function programVariantKey'), active.indexOf('async function prepare'))
    requireMatch(key, /engine\._programVariantKey\(object, material\)/, name + '复用 TwinEngine 完整 Three 变体键')
    for (const [label, pattern] of [
      ['顶点颜色分量', /colorItemSize/], ['morph 属性', /morph/], ['裁剪交集', /material\.clipIntersection/],
    ]) requireMatch(key, pattern, name + '预热去重键包含' + label)
    requireMatch(engineKey, /return \[object\.isPoints[\s\S]*?material\.type[\s\S]*?material\.side[\s\S]*?material\.transparent/, name + 'TwinEngine 键包含 Three 材质和对象状态')
    requireMatch(active, /engine\.renderer\.render\(engine\.scene, engine\.camera\)/, name + '使用真实场景渲染')
    requireMatch(active, /new Set\(renderer\.info\.programs \|\| \[\]\)[\s\S]*?program\.getUniforms\(\)/, name + '链接渲染新增程序')
    requireMatch(active, /for \(const item of sceneObjects\) item\.visible = item\.isLight[\s\S]*?item\.visible = true/, name + '仅显示目标对象及必要的光源')
    requireMatch(active, /finally \{[\s\S]*?item\.visible = visible[\s\S]*?setScissor\(scissor\.[\s\S]*?setViewport\(viewport\./, name + '无论成功失败都恢复可见性和绘制区域')
    if (/createProgramSample|makeSample|warmScene|WebGLRenderTarget|setRenderTarget\s*\(/.test(active)) throw new Error('T26-FIX-13e 不变量失败：' + name + '不得创建代用样本或渲染目标')
  }
  requireMatch(dispatch, /finally \{ if \(!engine\.disposed\) \{ sceneRoot\.visible = true; engine\.resume\('dispatch-scene-assembly'\); engine\.markActive\(100\)/, '调度预热失败后仍然显形并恢复引擎')
  requireMatch(levee, /finally \{ if \(!engine\.disposed\) \{ sceneRoot\.visible = true; engine\.resume\('levee-scene-assembly'\); engine\.markActive\(100\); loaderReadyRef\.current = true; setLoadProgress\(1\)/, '堤防预热失败后仍然显形并推进进度')
  requireMatch(world, /this\.root\.visible = true[\s\S]*?this\.engine\.resume\('reservoir-scene-assembly'\)[\s\S]*?scheduleReservoirIdle\(startDetails\)/, '水库占位在空闲预热前显形并恢复引擎')
  requireMatch(world, /prepareReservoirLowGpuPrograms\(this\.engine, this\.root, this\.diagnostics, 'reservoir-placeholder', 1\)[\s\S]*?createSceneLoader\(this\.engine, this\.root, \[\.\.\.modelTasks, detailTask\]/, '水库空闲预热结束后继续渐进加载详情')
  requireMatch(world, /onDone: \(\) => \{ if \(!this\.disposed && !this\.engine\.disposed\) \{ this\.updateDefaultView\(\); this\.props\.onLoadProgress\?\.\(1\) \} \}/, '水库详情渐进加载完成后按真实模型包围盒更新默认视角并推进到 100%')

  class MockNode {
    constructor({ visible = true, material = null, light = false, instanced = false, instanceColor = false } = {}) {
      this.visible = visible; this.material = material; this.isLight = light; this.isInstancedMesh = instanced; this.instanceColor = instanceColor
      this.geometry = material ? { attributes: {} } : null; this.children = []; this.parent = null; this.userData = {}
    }
    add(child) { child.parent = this; this.children.push(child); return child }
    traverse(callback) { callback(this); for (const child of this.children) child.traverse(callback) }
  }
  class MockThree160Renderer {
    constructor() { this.info = { programs: [] }; this.numClippingPlanes = 0; this.target = null; this.throwOnRender = false }
    cacheKey(object, material) { return [material.type, object.isInstancedMesh ? 1 : 0, object.instanceColor ? 1 : 0, this.numClippingPlanes, !!material.transparent, material.side].join('|') }
    addProgram(key) {
      let program = this.info.programs.find(item => item.cacheKey === key)
      if (!program) { program = { cacheKey: key, getUniforms() {} }; this.info.programs.push(program) }
      return program
    }
    compile(scene) {
      scene.traverse(object => {
        if (!object.material) return
        for (const material of Array.isArray(object.material) ? object.material : [object.material]) this.addProgram(this.cacheKey(object, material))
      })
    }
    render(scene) {
      if (this.throwOnRender) throw new Error('mock render failure')
      scene.traverse(object => {
        if (!object.material) return
        for (let ancestor = object; ancestor; ancestor = ancestor.parent) if (!ancestor.visible) return
        for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
          this.numClippingPlanes = material.clippingPlanes?.length || 0
          this.addProgram(this.cacheKey(object, material))
        }
      })
    }
    getRenderTarget() { return this.target }
  }
  async function warmMockScene(engine, root) {
    const sceneObjects = []
    engine.scene.traverse(object => sceneObjects.push(object))
    const visibility = new Map(sceneObjects.map(object => [object, object.visible]))
    const targets = sceneObjects.filter(object => object.geometry && object.material)
    try {
      for (const object of targets) {
        for (const item of sceneObjects) item.visible = item.isLight && visibility.get(item)
        for (let item = object; item; item = item.parent) { item.visible = true; if (item === engine.scene) break }
        const before = engine.renderer.info.programs.length
        engine.renderer.render(engine.scene)
        if (engine.renderer.info.programs.length - before > 1) throw new Error('mock program budget exceeded')
        for (const [item, visible] of visibility) item.visible = visible
        await new Promise(resolve => setTimeout(resolve, 0))
      }
    } finally {
      for (const [item, visible] of visibility) item.visible = visible
      if (!engine.disposed) { root.visible = true; engine.resumed = true; engine.active = true; engine.progress = 1 }
    }
  }

  const scene = new MockNode(), rootNode = scene.add(new MockNode({ visible: false }))
  scene.add(new MockNode({ light: true }))
  const clippedMaterial = { type: 'Lambert', clippingPlanes: [{}], transparent: true, side: 2 }
  const clippedObject = rootNode.add(new MockNode({ material: clippedMaterial }))
  const mockRenderer = new MockThree160Renderer(), mockEngine = { scene, renderer: mockRenderer, disposed: false }
  mockRenderer.compile(scene)
  if (!mockRenderer.info.programs.some(program => program.cacheKey.split('|')[3] === '0')) throw new Error('T26-FIX-13e mock 未复现 compile 忽略可见性且沿用上次裁剪数')
  await warmMockScene(mockEngine, rootNode)
  const warmedClipped = mockRenderer.info.programs.find(program => program.cacheKey === 'Lambert|0|0|1|true|2')
  if (!warmedClipped) throw new Error('T26-FIX-13e mock 未链接真实剖切材质的 cacheKey')
  const beforeReveal = mockRenderer.info.programs.length
  mockRenderer.render(scene)
  if (mockRenderer.info.programs.length - beforeReveal !== 0) throw new Error('T26-FIX-13e mock 显形后新增了程序')
  if (mockRenderer.cacheKey(clippedObject, clippedMaterial) !== warmedClipped.cacheKey) throw new Error('T26-FIX-13e mock 剖切 cacheKey 与显形渲染不一致')

  const failingScene = new MockNode(), failingRoot = failingScene.add(new MockNode({ visible: false }))
  failingRoot.add(new MockNode({ material: { type: 'Lambert', clippingPlanes: [], transparent: false, side: 0 } }))
  const failingEngine = { scene: failingScene, renderer: new MockThree160Renderer(), disposed: false }
  failingEngine.renderer.throwOnRender = true
  try { await warmMockScene(failingEngine, failingRoot) } catch {}
  if (!failingRoot.visible || !failingEngine.resumed || !failingEngine.active || failingEngine.progress !== 1) throw new Error('T26-FIX-13e mock 预热失败后未显形或推进进度')
  return 'T26-FIX-13e：Three 0.160 渲染裁剪 mock、每片单程序、显形零增量与失败恢复检查通过'
}

async function checkT26Fix13f() {
  const read = path => readFile(join(root, path), 'utf8')
  const scenes = [
    ['调度', 'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx', 'async function prepareLowGpuProgramVariants('],
    ['堤防', 'src/pages/hydro/levee3d/Levee3D.jsx', 'async function prepareLowGpuProgramVariants('],
    ['水库', 'src/pages/hydro/dam3d/ReservoirDamWorld.js', 'export async function prepareReservoirLowGpuPrograms('],
  ]
  for (const [name, path, marker] of scenes) {
    const source = await read(path), start = source.indexOf(marker)
    const end = source.indexOf('\nfunction createSceneLoader', start)
    if (start < 0 || end < 0) throw new Error('T26-FIX-13f 不变量失败：' + name + '预热函数边界缺失')
    const warmup = source.slice(start, end)
    const loop = warmup.indexOf('for (let variantIndex = 0; variantIndex < variantEntries.length; variantIndex++)')
    const visibilitySnapshot = warmup.indexOf('const visibility = new Map()', loop)
    const viewportSnapshot = warmup.indexOf('renderer.getViewport(new THREE.Vector4())', loop)
    const smallViewport = warmup.indexOf('renderer.setViewport(0, 0, 1, 1)')
    const restoredViewport = warmup.indexOf('renderer.setViewport(viewport.x, viewport.y, viewport.z, viewport.w)', smallViewport)
    const render = warmup.indexOf('engine.renderer.render(engine.scene, engine.camera)')
    const restoredVisibility = warmup.indexOf('for (const [item, visible] of visibility) item.visible = visible', render)
    if (loop < 0 || visibilitySnapshot < loop || viewportSnapshot < loop) throw new Error('T26-FIX-13f 不变量失败：' + name + '必须在每个变体开始时读取可见性和视口')
    if (smallViewport < 0 || restoredViewport < 0 || /\bawait\b/.test(warmup.slice(smallViewport, restoredViewport))) throw new Error('T26-FIX-13f 不变量失败：' + name + '设置与恢复 1×1 视口之间不得 await')
    if (render < 0 || restoredVisibility < render || /\bawait\b/.test(warmup.slice(render, restoredVisibility))) throw new Error('T26-FIX-13f 不变量失败：' + name + '渲染后必须在同一同步段恢复可见性')
    if (!/for \(const item of sceneObjects\) item\.visible = item\.isLight && visibility\.get\(item\)[\s\S]*?engine\.renderer\.render\(engine\.scene, engine\.camera\)/.test(warmup)) throw new Error('T26-FIX-13f 不变量失败：' + name + '可见性隔离与真实渲染必须在同一同步段')
    if (/renderer\s*\.\s*compile(?:Async)?\s*\(/.test(warmup)) throw new Error('T26-FIX-13f 不变量失败：' + name + '不得使用 renderer.compile 或 compileAsync 预热')
    if (!warmup.includes('program-per-task budget exceeded') || !warmup.includes('getRenderTarget?.() !== null') || !warmup.includes('program-prewarm-error') || !warmup.includes('fix13e-diagnostic')) throw new Error('T26-FIX-13f 不变量失败：' + name + '必须保留预算、默认目标、错误诊断与 FIX-13e 记录')
  }

  class MockNode {
    constructor(name, { visible = true, light = false, material = null } = {}) {
      this.name = name; this.visible = visible; this.isLight = light; this.material = material
      this.geometry = material ? {} : null; this.children = []; this.parent = null; this.userData = {}
    }
    add(child) { child.parent = this; this.children.push(child); return child }
    traverse(callback) { callback(this); for (const child of this.children) child.traverse(callback) }
  }
  class MockThree160Renderer {
    constructor() {
      this.info = { programs: [] }; this.target = null
      this.viewport = { x: 0, y: 0, z: 640, w: 480 }; this.scissor = { x: 3, y: 4, z: 320, w: 240 }; this.scissorTest = false
    }
    getRenderTarget() { return this.target }
    getViewport(out) { return Object.assign(out, this.viewport) }
    getScissor(out) { return Object.assign(out, this.scissor) }
    getScissorTest() { return this.scissorTest }
    setViewport(x, y, z, w) { this.viewport = { x, y, z, w } }
    setScissor(x, y, z, w) { this.scissor = { x, y, z, w } }
    setScissorTest(value) { this.scissorTest = value }
    setSize(width, height) { this.viewport = { x: 0, y: 0, z: width, w: height } }
    addProgram(key) {
      let program = this.info.programs.find(item => item.cacheKey === key)
      if (!program) { program = { cacheKey: key, linked: false, getUniforms() { this.linked = true } }; this.info.programs.push(program) }
      return program
    }
    render(scene) {
      if (this.viewport.z !== 1 || this.viewport.w !== 1 || this.scissor.z !== 1 || this.scissor.w !== 1 || !this.scissorTest) throw new Error('mock render escaped 1×1 viewport')
      scene.traverse(object => {
        if (!object.material) return
        for (let item = object; item; item = item.parent) if (!item.visible) return
        this.addProgram(object.name + '|' + object.material.type)
      })
    }
  }
  const scene = new MockNode('scene'), mockRoot = scene.add(new MockNode('hidden-root', { visible: false }))
  const first = mockRoot.add(new MockNode('first', { material: { type: 'Lambert' } }))
  const second = mockRoot.add(new MockNode('second', { material: { type: 'Phong' } }))
  scene.add(new MockNode('light', { light: true }))
  const renderer = new MockThree160Renderer(), originalVisibility = new Map()
  scene.traverse(object => originalVisibility.set(object, object.visible))
  const assertOriginalVisibility = where => {
    scene.traverse(object => { if (object.visible !== originalVisibility.get(object)) throw new Error('T26-FIX-13f mock ' + where + '可见性未恢复：' + object.name) })
  }
  const engine = { scene, renderer, camera: {}, lowGpu: true, disposed: false }
  const targets = [first, second]
  for (let index = 0; index < targets.length; index++) {
    const object = targets[index], visibility = new Map()
    scene.traverse(item => visibility.set(item, item.visible))
    const sceneObjects = [...visibility.keys()].filter(item => item !== scene)
    const viewport = renderer.getViewport({}), scissor = renderer.getScissor({}), scissorTest = renderer.getScissorTest()
    try {
      renderer.setScissorTest(true); renderer.setScissor(0, 0, 1, 1); renderer.setViewport(0, 0, 1, 1)
      for (const item of sceneObjects) item.visible = item.isLight && visibility.get(item)
      for (let item = object; item; item = item.parent) { item.visible = true; if (item === scene) break }
      const before = new Set(renderer.info.programs)
      renderer.render(scene)
      for (const program of renderer.info.programs.filter(item => !before.has(item))) program.getUniforms()
    } finally {
      for (const [item, visible] of visibility) item.visible = visible
      renderer.setScissor(scissor.x, scissor.y, scissor.z, scissor.w); renderer.setScissorTest(scissorTest)
      renderer.setViewport(viewport.x, viewport.y, viewport.z, viewport.w)
    }
    if (index + 1 < targets.length) {
      assertOriginalVisibility('await 前')
      await new Promise(resolve => setTimeout(() => {
        assertOriginalVisibility('让出期间')
        renderer.setSize(960, 540)
        assertOriginalVisibility('setSize 后')
        resolve()
      }, 0))
      assertOriginalVisibility('await 后')
    }
  }
  if (renderer.viewport.x !== 0 || renderer.viewport.y !== 0 || renderer.viewport.z !== 960 || renderer.viewport.w !== 540) throw new Error('T26-FIX-13f mock 预热结束后覆盖了 setSize 的新视口')
  if (renderer.info.programs.length !== 2 || renderer.info.programs.some(program => !program.linked)) throw new Error('T26-FIX-13f mock 未同步链接两个变体程序')
  assertOriginalVisibility('预热结束')
  return 'T26-FIX-13f：逐变体状态快照、同步恢复、resize 保留与 Three 0.160 程序链接检查通过'
}

async function checkT26Fix13g() {
  const read = path => readFile(join(root, path), 'utf8')
  const scenes = [
    ['调度', 'src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx', 'async function prepareLowGpuProgramVariants('],
    ['堤防', 'src/pages/hydro/levee3d/Levee3D.jsx', 'async function prepareLowGpuProgramVariants('],
    ['水库', 'src/pages/hydro/dam3d/ReservoirDamWorld.js', 'export async function prepareReservoirLowGpuPrograms('],
  ]
  const sources = new Map()
  for (const [name, path, marker] of scenes) {
    const source = await read(path), start = source.indexOf(marker), end = source.indexOf('\nfunction createSceneLoader', start)
    if (start < 0 || end < 0) throw new Error('T26-FIX-13g 不变量失败：' + name + '预热边界缺失')
    const warmup = source.slice(start, end), guard = warmup.indexOf('if (renderer.getRenderTarget?.() !== null)'), traversal = warmup.indexOf('root.traverse(object =>')
    if (guard < 0 || traversal < 0 || guard > traversal) throw new Error('T26-FIX-13g 不变量失败：' + name + '必须先确认默认渲染目标')
    if (!source.includes('function programVariantKey(engine, object, material') || !source.includes('engine._programVariantKey(object, material)') || !source.includes('!!material.clipIntersection')) throw new Error('T26-FIX-13g 不变量失败：' + name + '必须按 Three shader 键与裁剪交集分组')
    if (!source.includes('geometry.attributes?.color?.itemSize') || !source.includes('geometry.morphAttributes') || !source.includes('geometry.morphTargetsRelative') || !source.includes('object.isBatchedMesh')) throw new Error('T26-FIX-13g 不变量失败：' + name + '必须区分 Three 几何 shader 属性')
    if (!source.includes('programRepresentativeCost(object)') || !source.includes('cost < current.cost')) throw new Error('T26-FIX-13g 不变量失败：' + name + '必须选择同组最小几何体预热')
    if (source.includes("extensions?.get('KHR_parallel_shader_compile')") || source.includes('renderer.debug.checkShaderErrors = false')) throw new Error('T26-FIX-13g 不变量失败：' + name + '不得重复初始化引擎 lowGpu 编译设置')
    if (!warmup.includes('representativeDrawCount: entry.cost')) throw new Error('T26-FIX-13g 不变量失败：' + name + '必须记录预热代表几何成本')
    sources.set(name, source)
  }

  const reservoirView = await read('src/pages/hydro/dam3d/ReservoirDam3D.jsx')
  const reservoirWorld = sources.get('水库'), terrain = await read('src/pages/hydro/dam3d/models/hyd_terrain_lake.js')
  if (reservoirView.includes("extensions?.get('KHR_parallel_shader_compile')") || reservoirView.includes('renderer.debug.checkShaderErrors = false')) throw new Error('T26-FIX-13g 不变量失败：水库页面不得重复初始化引擎 lowGpu 编译设置')
  for (const marker of ['fix13g-reservoir-engine-ready', 'fix13g-reservoir-world-effect-enter', 'fix13g-reservoir-world-build-resolved']) {
    if (!reservoirView.includes(marker)) throw new Error('T26-FIX-13g 不变量失败：ReservoirDam3D 缺少阶段计时 ' + marker)
  }
  for (const marker of ['fix13g-reservoir-build-enter', 'fix13g-reservoir-build-return', 'fix13g-reservoir-prewarm-start', 'fix13g-reservoir-before-first-frame']) {
    if (!reservoirWorld.includes(marker)) throw new Error('T26-FIX-13g 不变量失败：ReservoirDamWorld 缺少阶段计时 ' + marker)
  }
  if (!terrain.includes('terrainGeometrySliced(opts.onBuildSlice, 128, 88)') || !terrain.includes('opts.onBuildSlice, 64)') || !terrain.includes('terrainGeometry(), waterSurface(-65, -3.68, 9, P.effluent)')) throw new Error('T26-FIX-13g 不变量失败：只允许 lowGpu 降低 DEM / 水面分段')

  const keyFunction = reservoirWorld.match(/function programVariantKey\(engine,[\s\S]*?\n\}/)?.[0]
  const costFunction = reservoirWorld.match(/function programRepresentativeCost\(object\)[\s\S]*?\n\}/)?.[0]
  if (!keyFunction || !costFunction) throw new Error('T26-FIX-13g mock 缺少实际分组 helper')
  const makeKey = new Function('return (' + keyFunction + ')')()
  const representativeCost = new Function('return (' + costFunction + ')')()
  const mockEngine = { _programVariantKey(object, material) { return [material.type, Object.keys(object.geometry.attributes).sort().join(','), material.side, material.transparent, material.clippingPlanes?.length || 0, material.clipShadows].join(':') } }
  const geometry = count => ({ attributes: { position: { count, itemSize: 3 }, uv: { itemSize: 2 }, color: { itemSize: 3 } }, index: { count: count * 3 }, groups: [], drawRange: { count: Infinity } })
  const material = { type: 'MeshLambertMaterial', side: 2, transparent: false, vertexColors: true, clippingPlanes: null, clipShadows: false, clipIntersection: false }
  const large = { geometry: geometry(300), isInstancedMesh: false }, small = { geometry: geometry(3), isInstancedMesh: false }
  const largeKey = makeKey(mockEngine, large, material, null, false), smallKey = makeKey(mockEngine, small, material, null, false)
  if (largeKey !== smallKey || representativeCost(small) >= representativeCost(large)) throw new Error('T26-FIX-13g mock 未合并同 shader 几何或未优先选小几何')
  const representatives = new Map([[largeKey, { object: large, cost: representativeCost(large) }]])
  const candidateCost = representativeCost(small), current = representatives.get(smallKey)
  if (candidateCost < current.cost) representatives.set(smallKey, { object: small, cost: candidateCost })
  if (representatives.size !== 1 || representatives.get(largeKey).object !== small) throw new Error('T26-FIX-13g mock 同 shader 变体未去重')
  const uv2 = { geometry: { ...geometry(3), attributes: { ...geometry(3).attributes, uv2: {} } }, isInstancedMesh: false }
  if (makeKey(mockEngine, uv2, material, null, false) === smallKey) throw new Error('T26-FIX-13g mock 未区分 uv2 shader 变体')
  const colorAlpha = { geometry: { ...geometry(3), attributes: { ...geometry(3).attributes, color: { itemSize: 4 } } }, isInstancedMesh: false }
  if (makeKey(mockEngine, colorAlpha, material, null, false) === smallKey) throw new Error('T26-FIX-13g mock 未区分 vertex alpha shader 变体')
  const plane = {}, clippedKey = makeKey(mockEngine, small, material, [plane], true)
  if (clippedKey === smallKey || material.clippingPlanes !== null || material.clipShadows !== false) throw new Error('T26-FIX-13g mock 未隔离裁剪键或未恢复材质状态')
  material.clipIntersection = true
  if (makeKey(mockEngine, small, material, null, false) === smallKey) throw new Error('T26-FIX-13g mock 未区分 clipIntersection')
  return 'T26-FIX-13g：完整 shader 键、裁剪变体、轻几何预热、启动计时与 lowGpu LOD mock 检查通过'
}

async function checkT26Fix13h() {
  const read = path => readFile(join(root, path), 'utf8')
  const [engine, reservoir, world, terrain, dispatch, levee] = await Promise.all([
    read('src/components/twin3d/TwinEngine.js'),
    read('src/pages/hydro/dam3d/ReservoirDam3D.jsx'),
    read('src/pages/hydro/dam3d/ReservoirDamWorld.js'),
    read('src/pages/hydro/dam3d/models/hyd_terrain_lake.js'),
    read('src/pages/drainage/dispatch3d/DispatchSandtable3D.jsx'),
    read('src/pages/hydro/levee3d/Levee3D.jsx'),
  ])
  const requireText = (text, snippet, label) => { if (!text.includes(snippet)) throw new Error('T26-FIX-13h 不变量失败：' + label) }
  requireText(engine, 'if (renderer.debug) renderer.debug.checkShaderErrors = false', 'TwinEngine 关闭 lowGpu 着色器日志读回')
  requireText(engine, "renderer.extensions?.get?.('KHR_parallel_shader_compile')", 'TwinEngine 预取可选并行编译扩展')
  for (const marker of ['fix13h-engine-create-start', 'fix13h-engine-create-end', 'fix13h-first-frame-render-start', 'fix13h-first-frame-render-end']) requireText(engine, marker, 'TwinEngine 缺少起止边界 ' + marker)
  for (const [name, source] of [['调度', dispatch], ['堤防', levee], ['水库', reservoir]]) {
    if (source.includes("KHR_parallel_shader_compile") || source.includes('checkShaderErrors = false')) throw new Error('T26-FIX-13h 不变量失败：' + name + '页面重复设置 TwinEngine 已处理的选项')
  }
  const placeholderLoader = world.indexOf('createSceneLoader(this.engine, this.root, [placeholderTask]')
  const firstVisible = world.indexOf('this.root.visible = true', placeholderLoader)
  const placeholderWarmup = world.indexOf("prepareReservoirLowGpuPrograms(this.engine, this.root, this.diagnostics, 'reservoir-placeholder', 1)", firstVisible)
  const detailsLoader = world.indexOf('createSceneLoader(this.engine, this.root, [...modelTasks, detailTask]', placeholderWarmup)
  if (placeholderLoader < 0 || firstVisible < placeholderLoader || placeholderWarmup < firstVisible || detailsLoader < placeholderWarmup) throw new Error('T26-FIX-13h 不变量失败：占位物必须先显示，再空闲预热后启动非首屏模型')
  requireText(world, 'if (this.engine.lowGpu) model.visible = false', '新模型保持隐藏直到真实对象预热完成')
  requireText(world, 'onMounted: prewarmAdded', '新模型挂载后执行逐对象预热')
  requireText(world, 'await prepareReservoirLowGpuPrograms(this.engine, addition, this.diagnostics)', '逐个预热新增真实模型')
  requireText(world, 'this.engine._startupReady = true', '记录占位物后的首帧耗时')
  requireText(world, 'importMs: Math.round(importMs), modelBuildMs: Math.round(modelBuildMs), sliceCount: slices.count, maxSliceMs: Math.round(slices.maxMs)', '分开记录模块导入、模型构造与最大切片耗时')
  for (const marker of ['fix13h-reservoir-module-eval-start', 'fix13h-reservoir-module-eval-end', 'fix13h-model-module-eval-start', 'fix13h-model-module-eval-end', 'fix13h-model-geometry-build-start', 'fix13h-model-geometry-build-end', 'fix13h-reservoir-placeholder-build-start', 'fix13h-reservoir-placeholder-build-end']) requireText(world, marker, 'ReservoirDamWorld 缺少阶段边界 ' + marker)
  requireText(world, 'synchronousMs: Math.round(synchronousMs), elapsedMs: Math.round(performance.now() - started)', '异步任务同时记录同步段和总耗时')
  requireText(terrain, 'terrainGeometrySliced(opts.onBuildSlice, 128, 88)', 'lowGpu DEM 使用 128×88')
  requireText(terrain, 'opts.onBuildSlice, 64)', 'lowGpu 水面使用 64×64')
  requireText(terrain, 'if (!opts.lowGpu) return assembleModel(opts, terrainGeometry(), waterSurface(-65, -3.68, 9, P.effluent), waterSurface(20, 65, 0.9, P.clarified))', '常规画质保留原始 DEM 和水面分段')
  return 'T26-FIX-13h：首屏分阶段显示、低显卡设置单点初始化与长任务分段计时检查通过'
}

async function checkT26Fix12() {
  const read = path => readFile(join(root, path), 'utf8')
  const engine = await read('src/components/twin3d/TwinEngine.js')
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-12 不变量失败：' + label) }
  requireMatch(engine, /for \(let offset = 0; offset < samples\.length; offset \+= 1\)[\s\S]*this\.lowGpu && !await this\._waitForLowGpuCompileSlot\(\)/, 'lowGpu 每个宏任务只准备一个 program')
  requireMatch(engine, /const PREPARE_SLICE_MS = 150/, '预热宏任务切片预算')
  requireMatch(engine, /performance\.now\(\) - sliceStarted >= PREPARE_SLICE_MS/, '预热切片超过预算后让出主线程')
  requireMatch(engine, /_forceWarmProgram\(object, material\)/, '每个 lowGpu program 使用实际渲染对象同步预热')
  if (/_warmRenderTarget|setRenderTarget\(/.test(engine)) throw new Error('T26-FIX-12 不变量失败：预热不得使用 WebGLRenderTarget 强制链接')
  requireMatch(engine, /renderer\.render\(this\.scene, this\.camera\)/, '使用实际场景与相机渲染预热对象')
  requireMatch(engine, /renderer\.getRenderTarget\(\) !== null/, '仅在默认渲染目标为空时预热')
  requireMatch(engine, /setScissorTest\(true\)[\s\S]*setScissor\(0, 0, 1, 1\)[\s\S]*setViewport\(0, 0, 1, 1\)/, '预热限于默认目标一个像素')
  requireMatch(engine, /program\.getUniforms\?\.\(\)/, '逐个 program 触发链接与 uniforms 查询')
  requireMatch(engine, /threeCacheKey[\s\S]*linkMs/, '记录 three cacheKey 与链接耗时')
  requireMatch(engine, /post-first-frame-programs[\s\S]*programCacheKeys[\s\S]*programNames[\s\S]*candidates/, '记录首帧后三秒新增 program 与对象材质候选')
  requireMatch(engine, /_preparedProgramKeys = new Set\(\)[\s\S]*this\._preparedProgramKeys\.has\(key\)/, '按 program 变体键去重预热')
  requireMatch(engine, /!!material\.forceSinglePass/, '变体键包含 forceSinglePass 状态')
  requireMatch(engine, /renderer\.localClippingEnabled = !!this\.options\.clipping/, '裁剪只由场景 clipping 选项启用')
  requireMatch(engine, /this\.options\.clipping && this\._clipValues\.x != null/, 'lowGpu 保留 X 轴裁剪')
  requireMatch(engine, /this\.options\.clipping && this\._clipValues\.y != null/, 'lowGpu 保留 Y 轴裁剪')
  requireMatch(engine, /if \(this\._startupReady && !this\._startupFrameRecorded\)[\s\S]*programDelta/, '显示前完成预热且首帧 programDelta 可观测')
  if (/Object\.setPrototypeOf\(material/.test(engine)) throw new Error('T26-FIX-12 不变量失败：不得用原型替换 Standard 材质')
  requireMatch(engine, /source\.isMeshStandardMaterial \|\| source\.isMeshPhysicalMaterial[\s\S]*new THREE\.MeshLambertMaterial\([\s\S]*transparent: source\.transparent/, '低显卡 Standard 与 Physical 转为保留透明度的 Lambert')
  requireMatch(engine, /_lowGpuSharedMaterials = new Map\(\)[\s\S]*_shareLowGpuMaterial\(object, material\)[\s\S]*_isMutableLowGpuMaterial\(object, material\)/, '静态材质共享且可变材质保留独立实例')
  const progressiveScenes = [
    ['供水副泵房', 'src/pages/supply/sec3d/Secondary3D.jsx'],
    ['排水泵站', 'src/pages/drainage/pump3d/PumpStationWorld.js'],
    ['水闸洪水路由', 'src/pages/hydro/flood3d/FloodRouting3D.jsx'],
    ['水闸生态泄流', 'src/pages/hydro/gate3d/SluiceGate3D.jsx'],
    ['大坝安全监测', 'src/pages/hydro/safety3d/DamSafety3D.jsx'],
    ['等雨量场', 'src/pages/hydro/safety3d/RainField3D.jsx'],
    ['农村水站', 'src/pages/rural/rural3d/RuralStation3D.jsx'],
    ['农村供水水站', 'src/pages/supply/rural3d/RuralSupply3D.jsx'],
    ['水厂孪生', 'src/pages/supply/twin3d/WaterPlantWorld.js'],
  ]
  for (const [name, path] of progressiveScenes) requireMatch(await read(path), /mountProgressive\(/, name + '使用公共渐进挂载')
  const [secondary, damSafety, pumpWorld] = await Promise.all([
    read('src/pages/supply/sec3d/Secondary3D.jsx'),
    read('src/pages/hydro/safety3d/DamSafety3D.jsx'),
    read('src/pages/drainage/pump3d/PumpStationWorld.js'),
  ])
  requireMatch(secondary, /\[loadProgress, setLoadProgress\] = useState\(/, 'Secondary3D 声明加载进度 setter')
  requireMatch(damSafety, /arrowRodGeo[\s\S]*arrowHeadGeo[\s\S]*if \(!engine\.lowGpu\)[\s\S]*else[\s\S]*__pickMeta/, '大坝安全低显卡保留方向指示与测点点击数据')
  requireMatch(pumpWorld, /_recordFallbackModel/, '泵站模型回退记录函数')
  requireMatch(pumpWorld, /console\.warn/, '泵站模型回退告警')
  requireMatch(pumpWorld, /fallbackModels/, '泵站模型回退诊断列表')
  requireMatch(await read('src/pages/hydro/safety3d/DamSafety3D.jsx'), /stage\.name = 'dam-safety-stage'; stage\.visible = false/, '大坝安全场景完成预热后显示')
  requireMatch(await read('src/pages/supply/twin3d/WaterPlantWorld.js'), /onDone: \(\) => \{ if \(!this\.disposed\) \{ this\.root\.visible = true;/, '水厂全部构件预热后显示')
  requireMatch(await read('src/pages/rural/rural3d/RuralStation3D.jsx'), /model\.visible = false[\s\S]*onDone: \(\) => \{ if \(active\) \{ model\.visible = true;/, '农村污水站全部构件预热后显示')
  requireMatch(await read('src/pages/supply/rural3d/RuralSupply3D.jsx'), /model\.visible = false[\s\S]*onDone: \(\) => \{ if \(active\) \{ model\.visible = true;/, '农村供水站全部构件预热后显示')
  requireMatch(await read('src/components/twin3d/waterFx.js'), /group\.userData\.materialMutable = true/, '动态水效材质不进入共享缓存')
  return 'T26-FIX-12：同步预热、透明裁剪、方向指示、回退诊断及场景完成后显示检查通过'
}

async function checkT26Fix12d() {
  const read = path => readFile(join(root, path), 'utf8')
  const [engine, source, waterFx, ruralModel] = await Promise.all([
    read('src/components/twin3d/TwinEngine.js'),
    read('src/pages/supply/twin3d/WaterPlantWorld.js'),
    read('src/components/twin3d/waterFx.js'),
    read('src/pages/rural/rural3d/rural_wwtp_model.js'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-12d 不变量失败：' + label) }
  requireMatch(engine, /source\.isMeshStandardMaterial \|\| source\.isMeshPhysicalMaterial[\s\S]*new THREE\.MeshLambertMaterial/, 'lowGpu 将 Standard 与 Physical 网格材质改为 Lambert')
  requireMatch(engine, /material\.userData = \{ \.\.\.\(source\.userData \|\| \{\}\) \}/, '迁移材质 userData')
  requireMatch(engine, /material\.forceSinglePass = !!\(material\.transparent && material\.side === THREE\.DoubleSide\)/, 'lowGpu 双面透明材质只绘制一次')
  requireMatch(engine, /_forceWarmProgram\(object, material\)[\s\S]*object\.material = material[\s\S]*renderer\.render\(this\.scene, this\.camera\)[\s\S]*program\.getUniforms\?\.\(\)/, '在真实对象上通过 render 链接 program')
  requireMatch(engine, /visiblePath[\s\S]*this\.scene\.traverse[\s\S]*node\.visible = visiblePath\.has\(node\) \|\| lightPath\.has\(node\)/, '预热时只显示目标对象祖先链并保留灯光')
  requireMatch(engine, /opts\.beforePrepare\?\.\(object, additions, item\)[\s\S]*prepareMaterials\(child, item\.name\)/, '先应用场景状态再预热真实对象')
  if (/WebGLRenderTarget|setRenderTarget\(|Object\.setPrototypeOf/.test(engine)) throw new Error('T26-FIX-12d 不变量失败：预热禁止离屏目标和原型替换')
  requireMatch(source, /name: '场地地面'[\s\S]*name: '场区道路'[\s\S]*name: '场区围栏'[\s\S]*name: '入口标牌'[\s\S]*mountProgressive\(tasks, \{[\s\S]*onePerFrame: true/, '水厂场地和初始构件分成按帧任务')
  if (/prepareMaterials\(this\.root/.test(source)) throw new Error('T26-FIX-12d 不变量失败：水厂 task-build 不得包含同步 shader 预热')
  requireMatch(waterFx, /group\.userData\.materialMutable = true[\s\S]*mesh\.userData\.materialMutable = true/, '水效动态材质保留独立可变实例')
  requireMatch(waterFx, /setColor\(hex\) \{ mesh\.material\.color\.set\(hex\) \}/, '水面颜色更新写入转换后的实际材质')
  requireMatch(ruralModel, /root\.userData\.setShellOpacity = value => \{[\s\S]*root\.traverse/, '农村污水站壳体状态更新当前对象材质')
  requireMatch(ruralModel, /chambers\[4\]\.water\.material\.color\.setHex/, '农村污水站水质颜色更新当前对象材质')
  return 'T26-FIX-12d：低显卡材质精简、真实对象预热与水厂任务切片检查通过'
}

async function checkT26Fix12e() {
  const read = path => readFile(join(root, path), 'utf8')
  const engine = await read('src/components/twin3d/TwinEngine.js')
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-12e 不变量失败：' + label) }
  requireMatch(engine, /renderer\.getRenderTarget\(\) !== null[\s\S]*renderer\.render\(this\.scene, this\.camera\)/, 'lowGpu 默认目标真实 render 预热')
  requireMatch(engine, /getScissor\(new THREE\.Vector4\(\)\)[\s\S]*getViewport\(new THREE\.Vector4\(\)\)[\s\S]*setScissorTest\(true\)[\s\S]*setScissor\(previousScissor[\s\S]*setViewport\(previousViewport[\s\S]*setScissorTest\(previousScissorTest\)/, '恢复 scissor 与 viewport')
  requireMatch(engine, /await new Promise\(resolve => this\.lowGpu \? setTimeout\(resolve, 0\) : requestAnimationFrame\(resolve\)\)/, 'lowGpu 每个 program 后让出宏任务')
  requireMatch(engine, /catch \(error\) \{[\s\S]*warmup-error[\s\S]*this\.markActive\(500\)/, '预热失败可诊断且继续唤醒引擎')
  if (/renderer\.compile\(this\.scene/.test(engine)) throw new Error('T26-FIX-12e 不变量失败：禁止全场景 compile 预热')

  // three 0.160 compile traverses hidden objects using the last rendered
  // clipping count; render visits only visible objects and reads their planes.
  const cacheKey = (object, material, planes) => JSON.stringify([
    material.type, !!object.isInstancedMesh, !!object.instanceColor, planes,
    !!material.transparent, material.side,
  ])
  const makeNode = (name, material, visible = true) => ({
    name, material, visible, children: [], parent: null, isMesh: true,
    isInstancedMesh: false, instanceColor: null,
    add(child) { child.parent = this; this.children.push(child) },
  })
  const plainMaterial = { type: 'MeshBasicMaterial', clippingPlanes: null, transparent: true, side: 2 }
  const clippedMaterial = { type: 'MeshLambertMaterial', clippingPlanes: [{}], transparent: false, side: 0 }
  const scene = {
    visible: true, children: [], parent: null,
    traverse(fn) { const visit = node => { fn(node); node.children?.forEach(visit) }; visit(this) },
  }
  const stage = {
    name: 'hidden-stage', visible: false, children: [], parent: scene,
    add(child) { child.parent = this; this.children.push(child) },
  }
  scene.children.push(stage)
  const plain = makeNode('plain', plainMaterial), clipped = makeNode('clipped', clippedMaterial)
  stage.add(plain); stage.add(clipped)
  let currentPlanes = 0, failNextRender = false
  const programs = new Map(), renderedKeys = new Set()
  const addProgram = key => { if (!programs.has(key)) programs.set(key, { cacheKey: key, linked: false, getUniforms() { this.linked = true } }) }
  const renderer = {
    target: null, scissorTest: false, scissor: { x: 2, y: 3, z: 40, w: 50 }, viewport: { x: 0, y: 0, z: 640, w: 480 },
    getRenderTarget() { return this.target }, getScissorTest() { return this.scissorTest },
    getScissor(out) { return Object.assign(out, this.scissor) }, getViewport(out) { return Object.assign(out, this.viewport) },
    setScissor(x, y, z, w) { this.scissor = { x, y, z, w } }, setViewport(x, y, z, w) { this.viewport = { x, y, z, w } },
    setScissorTest(value) { this.scissorTest = value },
    compile(root) { root.traverse(object => { if (object.isMesh) addProgram(cacheKey(object, object.material, currentPlanes)) }) },
    render(root) {
      if (failNextRender) { failNextRender = false; throw new Error('mock render failure') }
      const visit = (object, parentVisible = true) => {
        const visible = parentVisible && object.visible
        if (visible && object.isMesh) {
          currentPlanes = object.material.clippingPlanes?.length || 0
          const key = cacheKey(object, object.material, currentPlanes)
          renderedKeys.add(key); addProgram(key)
        }
        object.children?.forEach(child => visit(child, visible))
      }
      visit(root)
    },
  }

  const staleCompileScene = { visible: true, children: [makeNode('compile-hidden', clippedMaterial, false)], traverse: scene.traverse }
  renderer.compile(staleCompileScene)
  const staleClipKey = cacheKey(staleCompileScene.children[0], clippedMaterial, 0)
  const realClipKey = cacheKey(clipped, clippedMaterial, 1)
  if (!programs.has(staleClipKey) || staleClipKey === realClipKey) throw new Error('T26-FIX-12e 不变量失败：mock compile 未体现 visible/clipping 行为')
  programs.clear(); currentPlanes = 0

  const warmErrors = []
  const warmOne = async (object, material) => {
    if (renderer.getRenderTarget() !== null) return 0
    const before = new Set(programs.values()), visibility = []
    const path = new Set()
    for (let node = object; node; node = node.parent) { path.add(node); if (node === scene) break }
    scene.traverse(node => {
      if (node.visible !== path.has(node)) { visibility.push([node, node.visible]); node.visible = path.has(node) }
    })
    const previousMaterial = object.material, oldScissor = { ...renderer.scissor }, oldViewport = { ...renderer.viewport }, oldTest = renderer.scissorTest
    try {
      object.material = material
      renderer.setScissorTest(true); renderer.setScissor(0, 0, 1, 1); renderer.setViewport(0, 0, 1, 1)
      renderer.render(scene)
      for (const program of programs.values()) if (!before.has(program)) program.getUniforms()
    } catch (error) { warmErrors.push(error.message) }
    finally {
      object.material = previousMaterial
      for (const [node, visible] of visibility.reverse()) node.visible = visible
      renderer.setScissor(oldScissor.x, oldScissor.y, oldScissor.z, oldScissor.w)
      renderer.setViewport(oldViewport.x, oldViewport.y, oldViewport.z, oldViewport.w)
      renderer.setScissorTest(oldTest)
    }
    if (renderer.scissor.x !== 2 || renderer.viewport.z !== 640 || renderer.scissorTest) throw new Error('T26-FIX-12e 不变量失败：mock render 未恢复渲染状态')
    return [...programs.values()].filter(program => !before.has(program)).length
  }

  const additionsPerSlice = []
  for (const [object, material] of [[plain, plainMaterial], [clipped, clippedMaterial]]) {
    additionsPerSlice.push(await warmOne(object, material))
    await new Promise(resolve => setTimeout(resolve, 0))
  }
  if (additionsPerSlice.some(count => count > 1)) throw new Error('T26-FIX-12e 不变量失败：每个让出片段最多新增一个 program')
  if (!renderedKeys.has(realClipKey) || !programs.has(realClipKey)) throw new Error('T26-FIX-12e 不变量失败：裁剪 cacheKey 与真实渲染不一致')
  if ([...programs.values()].some(program => !program.linked)) throw new Error('T26-FIX-12e 不变量失败：新增 program 未触发 getUniforms')
  stage.visible = true
  const beforeFirstFrame = programs.size
  renderer.render(scene)
  const afterFirstFrame = programs.size
  renderer.render(scene)
  if (afterFirstFrame - beforeFirstFrame !== 0 || programs.size - afterFirstFrame !== 0) throw new Error('T26-FIX-12e 不变量失败：首帧或后续帧新增 program')

  const failing = makeNode('failing', plainMaterial, false)
  stage.add(failing); failNextRender = true
  await warmOne(failing, plainMaterial)
  stage.visible = true // Progressive loading completes and exposes the stage.
  if (!stage.visible || warmErrors.length !== 1) throw new Error('T26-FIX-12e 不变量失败：预热失败后显形或错误记录缺失')
  return 'T26-FIX-12e：three 0.160 mock 验证逐变体预热、裁剪 cacheKey、零首帧增量与失败降级通过'
}

async function checkT26Fix12f() {
  const read = path => readFile(join(root, path), 'utf8')
  const [engine, network] = await Promise.all([
    read('src/components/twin3d/TwinEngine.js'),
    read('src/pages/drainage/net3d/UndergroundNetScene.js'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-12f 不变量失败：' + label) }
  requireMatch(engine, /renderer\.debug\s*\.\s*checkShaderErrors\s*=\s*false/, 'lowGpu 跳过 Three 的 shader debug 查询')
  requireMatch(engine, /renderer\.extensions\?\.get\?\.\('KHR_parallel_shader_compile'\)/, '场景创建前查询编译扩展')
  if (engine.indexOf("extensions?.get?.('KHR_parallel_shader_compile')") > engine.indexOf('this.scene = new THREE.Scene()')) throw new Error('T26-FIX-12f 不变量失败：编译扩展查询晚于场景创建')
  requireMatch(engine, /material\.customProgramCacheKey === THREE\.Material\.prototype\.customProgramCacheKey/, '用原型身份判断自定义 shader cache key')
  requireMatch(engine, /const mustRemovePbr = source\.isMeshStandardMaterial \|\| source\.isMeshPhysicalMaterial[\s\S]*if \(!canSimplify && !mustRemovePbr\) return source/, '自定义 shader 豁免不阻止 Standard/Physical 降级')
  requireMatch(engine, /_simplifyLowGpuMaterials\(this\.scene, 'pre-render-fallback', true\)[\s\S]*prepareMaterials\(this\.scene, 'late-low-gpu-materials', \{ skipMaterialSimplify: true \}\)/, '绘制前扫描整张场景并预热后显形')
  requireMatch(engine, /low-gpu-material-downgrade[\s\S]*objectPath: this\._objectPath\(object\)[\s\S]*materialType: source\.type/, '材质诊断记录对象层级与原类型')
  requireMatch(engine, /const pauseReason = 'low-gpu-program-prepare'[\s\S]*this\.pause\(pauseReason\)[\s\S]*this\.resume\(pauseReason\)/, '逐 program 预热期间暂停普通场景绘制')
  requireMatch(network, /typeof globalThis\.requestAnimationFrame === 'function'[\s\S]*globalThis\.requestAnimationFrame\(resolve\)[\s\S]*setTimeout\(resolve, 0\)/, '网络场景逐 program 预热间隔一个渲染帧')
  return 'T26-FIX-12f：lowGpu shader 查询、场景材质兜底与网络预热分帧检查通过'
}

async function checkDist() {
  const index = join(root, 'dist/index.html')
  const html = await readFile(index, 'utf8')
  if (/echarts/i.test(html)) fail(index, '首屏 HTML 不得引用 echarts')
  const assets = await filesUnder(join(root, 'dist/assets'))
  const entries = assets.filter(file => /^index-[^/]+\.js$/.test(relative(join(root, 'dist/assets'), file)))
  if (!entries.length) fail(index, '缺少 dist/assets/index-*.js 主入口产物')
  const scripts = [...html.matchAll(/<script\b[^>]*\bsrc\s*=\s*(["'])([^"']+)\1/gi)].map(match => match[2])
  if (!entries.some(file => scripts.some(src => src.split(/[?#]/)[0].endsWith('/assets/' + relative(dirname(file), file))))) {
    fail(index, 'HTML 未引用 index-*.js 主入口产物')
  }
  // 按未压缩字节数检查，避免依赖部署端的 gzip 配置；150 KB = 150000 字节。
  for (const file of entries) {
    const { size } = await stat(file)
    if (size >= 150_000) fail(file, '入口体积 ' + size + ' 字节，必须小于 150000 字节')
  }
  return '已检查构建 HTML 与 ' + entries.length + ' 个入口 JS'
}

try {
  const args = process.argv.slice(2)
  if (args.length > 1 || (args.length === 1 && args[0] !== '--dist')) {
    throw new Error('用法：node scripts/check.mjs [--dist]')
  }
  const result = await (args[0] === '--dist' ? checkDist() : checkSource())
  if (errors.length) {
    process.stderr.write(errors.join('\n') + '\n')
    process.exitCode = 1
  } else {
    process.stdout.write('质检通过：' + result + '\n')
  }
} catch (error) {
  process.stderr.write('质检失败：' + error.message + '\n')
  process.exitCode = 1
}

async function checkT26Fix12g() {
  const read = path => readFile(join(root, path), 'utf8')
  const [common, engine] = await Promise.all([
    read('src/pages/wwtp/twin3d/core/common.js'),
    read('src/components/twin3d/TwinEngine.js'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-12g 不变量失败：' + label) }
  requireMatch(common, /export function applyLamps\(lamps, status\)[\s\S]*lampOn === on && m\.userData\.appliedLampColor === colorKey\) continue/, 'applyLamps 对灯状态与颜色重复应用短路')
  requireMatch(common, /m\.material\?\.isMeshLambertMaterial[\s\S]*getAppliedLampMaterial\(m, color, on, lambert\)/, '保留已降级灯材质类型')
  requireMatch(engine, /LOW_GPU_FALLBACK_SCAN_INTERVAL_MS = 500[\s\S]*fallbackScanDue = this\.lowGpu && now - this\._lastLowGpuFallbackScanAt >= LOW_GPU_FALLBACK_SCAN_INTERVAL_MS[\s\S]*if \(fallbackScanDue && this\._simplifyLowGpuMaterials/, 'pre-render-fallback 每 500ms 扫描一次并保留全场景兜底')
  requireMatch(engine, /_lowGpuFallbackChurnReported\.has\(object\)[\s\S]*_recordTiming\('low-gpu-material-churn'/, '重复降级只记录一次 churn 事件')
  return 'T26-FIX-12g：灯材质幂等、lowGpu 扫描节流与 churn 保护静态检查通过'
}

try {
  process.stdout.write('质检通过：' + await checkT26Fix12g() + '\n')
} catch (error) {
  process.stderr.write('质检失败：' + error.message + '\n')
  process.exitCode = 1
}

async function checkT26Fix7BD() {
  const read = path => readFile(join(root, path), 'utf8')
  const [engine, waterWorld, secondary, rain, dam, gate, rainPage, project, source] = await Promise.all([
    'src/components/twin3d/TwinEngine.js',
    'src/pages/supply/twin3d/WaterPlantWorld.js',
    'src/pages/supply/sec3d/Secondary3D.jsx',
    'src/pages/hydro/safety3d/RainField3D.jsx',
    'src/pages/hydro/safety3d/DamSafety3D.jsx',
    'src/pages/hydro/gate3d/SluiceGate3D.jsx',
    'src/pages/hydro/Rain.jsx',
    'src/pages/hydro/Project.jsx',
    'src/pages/supply/Source.jsx',
  ].map(read))
  const requireText = (text, snippet, label) => {
    if (!text.includes(snippet)) throw new Error('T26-FIX-7BD 不变量失败：' + label)
  }
  requireText(engine, "addEventListener('pointerdown', this._onPointerDown)", '监听画布按下位置')
  requireText(engine, 'Math.hypot(e.clientX - down.x, e.clientY - down.y) >= 5', '拖拽结束不触发画布拾取')
  requireText(engine, 'this._findData(h) != null', '拾取略过地面与其他无设备数据的遮挡对象')
  requireText(engine, "removeEventListener('pointerdown', this._onPointerDown)", '销毁场景时移除拾取事件')
  requireText(waterWorld, 'this.onSelect?.(u ? { ...u, stageData: this.data?.stages?.[u.stage] || null } : null)', '水厂空白点击清除参数卡')
  requireText(waterWorld, 'for (const unit of this.units.values()) box.expandByObject(unit.group)', '水厂总览取景按构筑物包围盒计算')
  requireText(waterWorld, 'pos: [42, 140, 245]', '水厂全景以更正面角度展开构筑物')
  requireText(secondary, 'if (!obj) { setSelected(null); return }', '二供空白点击清除设备卡')
  requireText(rain, 'onSelect: data => pickRef.current?.(data?.id ?? null)', '雨量场空白点击清除测站信息')
  requireText(dam, 'onSelect: data => pickRef.current?.(data?.id ?? null)', '大坝测点场空白点击清除测点信息')
  requireText(gate, 'if (!data) onSelectGate?.(null)', '水闸空白点击清除选中设备')
  requireText(rainPage, 'sceneStationId === undefined ? cur?.id : sceneStationId', '雨量场保留初始默认项并支持显式清空')
  requireText(project, 'scenePointId === undefined ? curP?.id : scenePointId', '大坝测点保留初始默认项并支持显式清空')
  requireText(source, 'top: 122, left: 16, right: 16, bottom: 0', '沉浸舞台遮住底层面板')
  return 'T26-FIX-7BD：3D 空白拾取/拖拽与水厂取景/舞台边界检查通过'
}

async function checkT26Fix16e() {
  const scene = await readFile(join(root, 'src/pages/drainage/net3d/UndergroundNetScene.js'), 'utf8')
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-16e 不变量失败：' + label) }
  const framePaths = [
    ['updateArrows', 'const updateArrows =', '  updateArrows()'],
    ['updateSurgeIndicators', 'const updateSurgeIndicators =', '  const screenRadiusAt'],
    ['updatePipeJoints', 'const updatePipeJoints =', '  const updateScreenWidths'],
    ['updateScreenWidths', 'const updateScreenWidths =', '  const scheduleScreenWidthUpdate'],
    ['tick callback', 'engine?.setTick?.((t, dt) => {', '  }, { continuous: false })'],
  ]
  const temporaryThreeObjects = /\bnew\s+(?:THREE\s*\.\s*)?(?:Object3D|Vector[234]|Matrix[34]|Color|Quaternion)\s*\(/
  for (const [label, startMarker, endMarker] of framePaths) {
    const start = scene.indexOf(startMarker), end = scene.indexOf(endMarker, start)
    if (start < 0 || end < 0) throw new Error('T26-FIX-16e 不变量失败：无法定位 ' + label + ' 更新路径')
    if (temporaryThreeObjects.test(scene.slice(start, end))) throw new Error('T26-FIX-16e 不变量失败：' + label + ' 更新路径不得逐次创建 Three.js 临时对象')
  }
  requireMatch(scene, /const arrowDummy = new THREE\.Object3D\(\), arrowDelta = new THREE\.Vector3\(\), arrowColor = new THREE\.Color\(0x8fefff\)/, '箭头更新复用 Object3D、Vector3 与 Color')
  requireMatch(scene, /const surgeDummy = new THREE\.Object3D\(\)[\s\S]*const updateSurgeIndicators =/, '溢流动画在闭包中复用 Object3D')
  requireMatch(scene, /const widthUpdateDummy = new THREE\.Object3D\(\), widthCameraView = new THREE\.Matrix4\(\)/, '管径更新复用 Object3D 与 Matrix4')
  requireMatch(scene, /view: widthCameraView\.copy\(engine\.camera\.matrixWorldInverse\)/, '相机宽度更新复用 Matrix4 快照')
  return 'T26-FIX-16e：逐帧与相机更新路径复用 Three.js 临时对象检查通过'
}

async function checkT26Fix17a() {
  const read = path => readFile(join(root, path), 'utf8')
  const [reservoir, panel] = await Promise.all([
    read('src/pages/hydro/Reservoir.jsx'),
    read('src/pages/drainage/P5BPanel.jsx'),
  ])
  const requireText = (text, snippet, label) => {
    if (!text.includes(snippet)) throw new Error('T26-FIX-17a 不变量失败：' + label)
  }
  requireText(reservoir, 'payload.source !== \'实测\'', '缺失或非实测来源显示演示数据')
  requireText(reservoir, "<HudTag c={demoData ? 'yellow' : 'green'}>{demoData ? '演示数据' : '实测数据'}</HudTag>", '水库态势来源角标')
  requireText(reservoir, '<P5BPanel domain="hydro" topic="reservoir" title="一库一档态势 · 巡查与隐患" inline />', '水库页直接展示一库一档态势')
  if (/p5Archive|一库一档（巡查\/四全四管）/.test(reservoir)) throw new Error('T26-FIX-17a 不变量失败：移除旧档案/巡查详情入口')
  const metricsStart = panel.indexOf('function reservoirMetrics(data)')
  const summaryStart = panel.indexOf("if (topic === 'reservoir')")
  const tableStart = panel.indexOf('const group = data?.groups', summaryStart)
  if (metricsStart < 0 || summaryStart < 0 || tableStart < 0) throw new Error('T26-FIX-17a 不变量失败：缺少水库态势实现')
  const metrics = panel.slice(metricsStart, summaryStart)
  const summary = panel.slice(summaryStart, tableStart)
  for (const [snippet, label] of [
    ["label: '建档数'", '建档数态势'],
    ["label: '待巡查数'", '待巡查数态势'],
    ["label: '逾期巡查数'", '逾期巡查数态势'],
    ["label: '隐患数'", '隐患数态势'],
    ["to: '/biz/equip/ledger'", '档案深链'],
    ["to: '/biz/equip/inspect?tab=records'", '巡查深链'],
    ["to: '/biz/equip/inspect?tab=records&status=missed'", '逾期巡查深链'],
    ["to: '/biz/safety/hazards?src=plant'", '隐患深链'],
  ]) requireText(metrics, snippet, label)
  requireText(summary, "data?.source === '实测' ? '实测数据' : '演示数据'", '水库 P5 来源角标')
  if (summary.includes('p5b-table')) throw new Error('T26-FIX-17a 不变量失败：水库面板只保留态势与深链')
  return 'T26-FIX-17a：水库态势、业务深链与演示数据标记静态检查通过'
}

async function checkT26Fix15b() {
  const read = path => readFile(join(root, path), 'utf8')
  const [flood, api, style] = await Promise.all([
    read('src/pages/hydro/Flood.jsx'),
    read('src/pages/hydro/api.js'),
    read('src/pages/hydro/f2.css'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-15b 不变量失败：' + label) }
  requireMatch(flood, /jointFlood\(\)[\s\S]*一键发起联合预演/, '页面显示联排与预演入口')
  requireMatch(flood, /source === 'demo' \? '演示数据'[\s\S]*meta\?\.collectedAt/, '演示字段显示来源角标与采集时间')
  requireMatch(api, /jointFlood:.*\/hydro\/flood\/joint[\s\S]*jointFloodRehearsal:.*\/hydro\/flood\/joint\/rehearsal/, '前端 API 对应新路由')
  requireMatch(style, /\.y10-point\.backed[\s\S]*\.y10-point\.near[\s\S]*@media \(max-width: 1100px\)/, '顶托高亮及窄屏布局')
  return 'T26-FIX-15b：联排接口、来源标记、预演入口与布局静态检查通过'
}

async function checkT26Fix14a() {
  const read = path => readFile(join(root, path), 'utf8')
  const [pump, pumpModels, rain, secondary, room, skid, tank, pumpMaterials, supplyMaterials, runtime] = await Promise.all([
    read('src/pages/drainage/pump3d/PumpStationWorld.js'),
    Promise.all(['ps_wetwell.js', 'ps_pumps_crane.js', 'ps_storage_tank.js', 'ps_prefab.js'].map(name => read('src/pages/drainage/pump3d/models/' + name))).then(parts => parts.join('\n')),
    read('src/pages/hydro/safety3d/RainField3D.jsx'),
    read('src/pages/supply/sec3d/Secondary3D.jsx'),
    read('src/pages/supply/sec3d/sec_room.js'),
    read('src/pages/supply/sec3d/sec_skid.js'),
    read('src/pages/supply/sec3d/sec_tank.js'),
    read('src/pages/drainage/pump3d/lowGpu.js'),
    read('src/pages/supply/sec3d/lowGpu.js'),
    read('src/pages/drainage/pump3d/lowGpuRuntime.js'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-14a 不变量失败：' + label) }
  requireMatch(pump, /lowGpu: this\.engine\.lowGpu[\s\S]*?new THREE\.InstancedMesh\(postGeometry, postMaterial, 11\)/, '泵站模型接收 lowGpu 并合并重复围栏柱')
  requireMatch(pumpModels, /sceneMaterials\(STANDARD_M, opts\.lowGpu\)/, '泵站模型从构建开始选用 lowGpu 材质')
  requireMatch(pumpModels, /sceneSignalTower\(/, '泵站状态灯塔直接使用场景材质')
  requireMatch(pumpMaterials, /if \(!lowGpu\) return source[\s\S]*new THREE\.MeshLambertMaterial/, '泵站仅 lowGpu 使用 Lambert 材质')
  requireMatch(rain, /function surfaceGeometry\(samples, max, lowGpu = false\)[\s\S]*lowGpu \? 31 : NX - 1[\s\S]*function makeTerrain\(lowGpu = false\)[\s\S]*lowGpu \? 48 : 96[\s\S]*const contourStep = lowGpu \? 3\.4 : 1\.7/, '雨量主体降低 lowGpu 顶点与插值密度')
  requireMatch(rain, /const primary = new THREE\.Group\(\), decorations = new THREE\.Group\(\)[\s\S]*name: '雨量场主体'[\s\S]*name: '测站与次要装饰'[\s\S]*progress\.pct >= .5/, '雨量主体先准备显示并将装饰合并为一个批次')
  requireMatch(rain, /const poleGeometry[\s\S]*const poleMaterial = lowGpu \? new THREE\.MeshLambertMaterial[\s\S]*slice\(0, lowGpu \? 8 : 22\)/, '雨量站共享几何与材质并限制低显卡装饰数量')
  requireMatch(secondary, /build\(\{ state: stateRef\.current, lowGpu: engine\.lowGpu \}\)/, '二供模型构建接收硬件能力')
  for (const [name, source] of [['泵房主体', room], ['泵组', skid], ['水箱', tank]]) requireMatch(source, /sceneMaterials\(STANDARD_M, opts\.lowGpu\)/, name + '装配期间直接选择低显卡材质')
  requireMatch(supplyMaterials, /if \(!lowGpu\) return source[\s\S]*new THREE\.MeshLambertMaterial/, '二供仅 lowGpu 使用 Lambert 材质')
  requireMatch(runtime, /renderer\.getRenderTarget\(\) !== null[\s\S]*setScissor\(0, 0, 1, 1\)[\s\S]*setViewport\(0, 0, 1, 1\)[\s\S]*renderer\.render\(engine\.scene, engine\.camera\)[\s\S]*geometry\.setDrawRange\(drawRange\.start, drawRange\.count\)[\s\S]*await new Promise\(resolve => setTimeout\(resolve, 0\)\)/, '三场景逐变体使用默认目标、1×1 真实渲染并恢复状态')
  requireMatch(pump, /mountLowGpuScene\(this\.engine, tasks[\s\S]*onDone:/, '泵站模型批次汇总后预热再显示')
  requireMatch(secondary, /mountLowGpuScene\(engine, tasks, options\)/, '二供模型批次汇总后预热再显示')
  return 'T26-FIX-14a：泵站、雨量场与二供 lowGpu 装配及渐进准备结构检查通过'
}

async function checkT26Fix17b() {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, world] = await Promise.all([
    read('src/pages/hydro/dam3d/ReservoirDam3D.jsx'),
    read('src/pages/hydro/dam3d/ReservoirDamWorld.js'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-17b 不变量失败：' + label) }
  requireMatch(page, /cameraSnapshotRef = useRef\(null\)[\s\S]*?changedReservoir[\s\S]*?cameraSnapshotRef\.current = null[\s\S]*?initialView: savedView/, '同水库重建保存当前相机，不同水库清除快照')
  requireMatch(page, /onViewSnapshot: snapshot => \{ cameraSnapshotRef\.current = snapshot \}[\s\S]*?onView=\{key => \{ setView\(key\); worldRef\.current\?\.onViewSelected\(key\) \}\}/, '页面传递销毁时的相机快照并接收复位操作')
  requireMatch(world, /this\.engine\.camera\.position\.copy\(this\.initialView\.position\)[\s\S]*?this\.engine\.controls\.target\.copy\(this\.initialView\.target\)/, '重建时同时恢复相机位置和 OrbitControls target')
  requireMatch(world, /this\.props\.onViewSnapshot\?\.\(\{ reservoirId: this\.reservoirId, position: this\.engine\.camera\.position\.clone\(\), target: this\.engine\.controls\.target\.clone\(\) \}\)/, '销毁 World 前快照当前相机和 target')
  requireMatch(world, /updateDefaultView\(\) \{[\s\S]*?new THREE\.Box3\(\)[\s\S]*?box\.expandByObject\(model\)[\s\S]*?camera\.aspect[\s\S]*?this\.engine\.setViews\(\{ \.\.\.RESERVOIR_VIEWS, all: fittedView, reset:/, '完成后按真实模型包围盒和视口比例更新默认视角与复位视角')
  requireMatch(world, /onMounted: prewarmAdded,[\s\S]*?onDone: \(\) => \{[\s\S]*?this\.updateDefaultView\(\)/, '低显卡逐模型预热完成后才计算最终包围盒')
  requireMatch(world, /mountProgressive\(tasks,[\s\S]*?onDone: \(\) => \{[\s\S]*?this\.updateDefaultView\(\)/, '常规画质全部渐进任务完成后更新默认视角')
  const tick = world.slice(world.indexOf('  installTick()'), world.indexOf('  setProps(props)'))
  if (tick.includes('updateDefaultView')) throw new Error('T26-FIX-17b 不变量失败：包围盒取景不得在每帧计算')
  requireMatch(world, /engine\.animations\.length = 0[\s\S]*?this\.engine\.stopPatrol\(\)/, '场景重建时清理旧镜头动画和巡检定时器')
  return 'T26-FIX-17b：水库重建视角保留、跨水库复位与真实模型包围盒取景检查通过'
}

async function checkT26Fix17f() {
  const text = await readFile(join(root, 'src/pages/biz/OrderOps.jsx'), 'utf8')
  const requireText = (snippet, label) => {
    if (!text.includes(snippet)) throw new Error('T26-FIX-17f 不变量失败：' + label)
  }
  requireText('/order/dispatch/${o.source}/${o.id}/command', '下发按钮使用命令接口')
  requireText('确认下发调度指令？', '下发前二次确认')
  requireText('event.label', '状态时间线使用后端事件来源标签')
  requireText('模拟回执', '演示回执标签')
  requireText('设备回执', '设备回执标签')
  return 'T26-FIX-17f：命令接口、下发确认与回执时间线静态检查通过'
}

async function checkT26Fix18b() {
  const read = path => readFile(join(root, path), 'utf8')
  const [flood, panels, launch, menu, rules] = await Promise.all([
    'src/pages/drainage/Flood.jsx',
    'src/pages/drainage/flood/FloodPanels.jsx',
    'src/pages/biz/FloodLaunchOps.jsx',
    'src/pages/biz/menu.js',
    'src/pages/drainage/flood/waterlog.js',
  ].map(read))
  const requireText = (text, snippet, label) => { if (!text.includes(snippet)) throw new Error('T26-FIX-18b 不变量失败：' + label) }
  requireText(flood, 'currentWaterlog(', '主视图规范化来源与观测新鲜度')
  requireText(flood, "const cntL = lv => displayPts.filter(p => isFreshIot(p)", '实时计数只统计新鲜 IoT')
  requireText(flood, '.filter(p => isFreshIot(p) && (p.d > FLOOD_DEPTH_CM.yellow', '实时预警列表排除演示与陈旧')
  requireText(flood, '演示/陈旧数据不计实时预警', '图例明确说明实时统计口径')
  requireText(flood, 'SOURCE_META.seed.color', '地图图例显示演示颜色')
  requireText(flood, 'SOURCE_META.stale.color', '地图图例显示陈旧颜色')
  requireText(flood, 'live ? DEPTH_COLOR[lv] : source.color', '非实时点位不显示实时等级色')
  requireText(panels, 'pointSourceMeta(selPt)', '详情与主视图使用相同来源标签')
  requireText(panels, 'isFreshIot(selPt)', '详情与主视图使用相同来源判定')
  requireText(panels, '观测时刻：', '详情显示观测时刻')
  requireText(panels, '不计实时预警', '详情显示预警可用性')
  if (panels.split('source=demo').length !== 3) throw new Error('T26-FIX-18b 不变量失败：F06/F07 必须分别标出演示来源')
  for (const forbidden of ['floodLaunchUpdate', '确认启动', '解除预案']) if (flood.includes(forbidden)) throw new Error('T26-FIX-18b 不变量失败：驾驶舱不得办理启动单状态流转')
  requireText(flood, '生成待办', '驾驶舱保留草稿入口')
  requireText(flood, "to='/biz/safety/flood-launch' params={{ from: '/drainage/flood' }}", '跳转业务办理并保留返回来源')
  requireText(launch, "can('safety.flood.edit')", '启动单操作复用后端权限码')
  for (const status of ['confirmed', 'cancelled', 'closed']) requireText(launch, "['" + status + "',", '业务页承载状态流转 ' + status)
  requireText(launch, "http.patch('/biz/drainage/flood/launches/' + encodeURIComponent(item.batch), { status })", '业务页复用 DR3 启动单状态接口')
  requireText(menu, "s('flood-launch', '防汛启动单', { page: lazy(() => import('./FloodLaunchOps'))", '业务菜单注册新页面')
  if (menu.split("s('flood-launch'").length !== 2) throw new Error('T26-FIX-18b 不变量失败：业务菜单只能注册一个防汛启动单入口')
  requireText(rules, 'IOT_FRESH_MS = 30 * 60 * 1000', '30分钟新鲜度阈值')

  // 覆盖边界与伪造 freshness，防止只有来源标签却仍触发预警。
  const { currentWaterlog, isFreshIot, waterlogLevel, IOT_FRESH_MS, SOURCE_META } = await import('../src/pages/drainage/flood/waterlog.js')
  const now = Date.parse('2026-12-15T12:00:00Z')
  const point = { source: 'iot', freshness: 'fresh', observedAt: new Date(now - IOT_FRESH_MS).toISOString() }
  const assert = (ok, label) => { if (!ok) throw new Error('T26-FIX-18b 行为失败：' + label) }
  assert(isFreshIot(currentWaterlog(point, now)), '30分钟边界仍新鲜')
  assert(!isFreshIot(currentWaterlog(point, now + 1)), '超过30分钟自动过期')
  for (const source of ['seed', 'stale', undefined]) assert(!isFreshIot(currentWaterlog({ ...point, source }, now)), '演示/陈旧/缺少来源不得预警')
  for (const observedAt of [null, 'invalid', new Date(now + 1).toISOString()]) assert(!isFreshIot(currentWaterlog({ ...point, observedAt }, now)), '缺少/无效/未来观测不得预警')
  assert(new Set(Object.values(SOURCE_META).map(x => x.color)).size === 3, '三种来源颜色不同')
  for (const [depth, level] of [[0.5, 'none'], [0.51, 'blue'], [15, 'blue'], [15.01, 'yellow'], [27, 'yellow'], [27.01, 'red']]) assert(waterlogLevel(depth) === level, '水深边界 ' + depth)
  return 'T26-FIX-18b：防汛来源、新鲜度、演示隔离与业务启动单边界检查通过'
}

async function checkT26Fix16c() {
  const read = path => readFile(join(root, path), 'utf8')
  const readOptional = async path => {
    try { return await read(path) } catch (error) {
      if (error.code === 'ENOENT') return null
      throw error
    }
  }
  const [handler, api, common, page, scene, model, css, supplyHelper, supplyUi, supplyCommon] = await Promise.all([
    readOptional('../backend/internal/handler/ext_supply_t25.go'),
    readOptional('../backend/internal/handler/ext_supply_t25_api.go'),
    readOptional('../backend/internal/handler/ext_supply_common.go'),
    read('src/pages/supply/RuralSupply.jsx'),
    read('src/pages/supply/rural3d/RuralSupply3D.jsx'),
    read('src/pages/supply/rural3d/rural_station_model.js'),
    read('src/pages/supply/rural3d/rural3d.css'),
    read('src/pages/supply/t29supf.js'),
    read('src/pages/supply/t29supf-ui.jsx'),
    read('src/pages/supply/common.jsx'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-16c 不变量失败：' + label) }
  if (handler && api && common) {
    requireMatch(handler, /type supRuralReading struct[\s\S]*?Source\s+string[\s\S]*?Quality\s+string[\s\S]*?CollectedAt \*time\.Time/, '农村读数携带来源、质量与采集时间')
    // T29-SUP：农村读数改读 iot_point_latest，按坏质量/非实测/过期/缺测/实测五态区分，不再合成种子读数。
    requireMatch(common, /func t29supReadLatest[\s\S]*?"quality_error"[\s\S]*?"non_measured"[\s\S]*?"stale"[\s\S]*?"missing"[\s\S]*?"measured"/, '农村读数明确区分缺测、过期、坏质量与实测')
    requireMatch(common, /func t29supRuralReadings[\s\S]*?"sup_rural_station"[\s\S]*?disinfection_status[\s\S]*?input_m3_day[\s\S]*?night_min_flow/, '农村读数只读绑定的最新值点位')
    requireMatch(handler, /func supT25RuralReadings[\s\S]*?supT25RuralReading\(nil, "missing", "missing"/, '无数据库的旧助手一律缺测，不合成种子')
    if (/supT25RuralReading\([^)]*"ext_seed"/.test(handler)) throw new Error('T26-FIX-16c 不变量失败：农村读数不得再以 ext_seed 合成')
    requireMatch(common, /func t29supRuralLeakZone[\s\S]*?inputM3d[\s\S]*?outputM3d[\s\S]*?Source == "measured"[\s\S]*?lossRatePct[\s\S]*?nightMinFlowM3h/, '农村分区漏损只用实测进出水表差')
    requireMatch(handler, /func supT25RuralDisinfection[\s\S]*?equipmentStatus[\s\S]*?doseMgL[\s\S]*?residualMgL/, '消毒设备、投加量与余氯反馈指标')
    requireMatch(handler, /func supT25RuralOffline[\s\S]*?"alertLevel": nil[\s\S]*?"source": "missing"/, '离线时长未接入时不分级告警')
    requireMatch(api, /h\.DB\.Scopes\(supPlantScope\(c\)\)[\s\S]*?"readings": readings[\s\S]*?"disinfection": disinfection[\s\S]*?"leakZone": leakZone/, '接口按 PlantIDs 过滤并返回逐项质量数据')
    requireMatch(api, /"dataMeta": t29supMeta\(nil, "农村站[^"]*缺测不计达标或告警"\)/, '接口显式声明缺测不计达标或告警')
    requireMatch(api, /"ts": t\.UnixMilli\(\), "readings": readings/, '24 小时曲线逐项返回带质量的读数')
    if (/"(?:pressMPa|flowM3h|cl|turb)": (?:pr|fl|cl|tb)\.Value/.test(api)) throw new Error('T26-FIX-16c 不变量失败：接口不输出缺少质量元数据的重复读数')
  } else if (handler || api || common) {
    throw new Error('T26-FIX-16c 不变量失败：农村供水后端静态检查源文件未完整挂载')
  }
  requireMatch(supplyHelper, /t29supfUsable = reading =>[\s\S]*?source === 'measured'[\s\S]*?q === 0[\s\S]*?t29supfNumber\(reading\.value\) != null/, '仅 q=0 的可信实测进入前端读数')
  requireMatch(supplyHelper, /quality_error: '坏质量'[\s\S]*?non_measured: '非实测'[\s\S]*?stale: '过期'[\s\S]*?missing: '未接入'[\s\S]*?ambiguous: '绑定重复'/, '缺测原因映射覆盖坏质量、非实测、过期、未接入和重复绑定')
  requireMatch(supplyHelper, /t29supfReadingText[\s\S]*?缺测（'[\s\S]*?t29supfState/, '缺测保留状态原因且不格式化为零')
  requireMatch(supplyHelper, /connectNulls: false/, '所有缺测折线断开空值')
  requireMatch(supplyHelper, /t29supfSources[\s\S]*?measured: '实测'[\s\S]*?seed: '演示\/台账种子'[\s\S]*?estimated: '推算'[\s\S]*?missing: '缺测'/, '来源标签使用统一中文口径')
  requireMatch(supplyUi, /t29supfTime\(meta\)[\s\S]*?meta\?\.note/, '页面元信息显示采集时间与 dataMeta.note')
  requireMatch(supplyUi, /暂无带来源的历史/, '空历史显示明确空态')
  requireMatch(supplyCommon, /connectNulls: false/, '供水通用折线不连接空值')
  requireMatch(page, /const T29supfReadingCell = T29supfReading[\s\S]*?<T29supfReadingCell reading=\{cur\.readings\?\.pressMPa\}[\s\S]*?<T29supfMeta data=\{ser\.data\}/, '页面读数显示来源、状态与采集时间')
  requireMatch(page, /暂无带来源的历史/, '农村空历史显示来源空态')
  requireMatch(page, /农村站绑定进出水表差/, '农村漏损说明绑定站点同日进出水表口径')
  if (/ext_seed|固定演示分区，非城市 DMA|RZ-[A-Z0-9-]+/.test(page)) throw new Error('T26-FIX-16c 不变量失败：农村页面不得标注已废弃的合成读数或固定分区')
  if (!supplyUi.includes('t29supfSources[reading?.source]') || !supplyUi.includes('t29supfReadingText(reading') || !page.includes('<T29supfReadingCell reading={cur.readings?.pressMPa}') || !scene.includes('<T29supfReading reading={readings.pressMPa}') || !scene.includes('<T29supfMeta meta={dataMeta}')) throw new Error('T26-FIX-16c 不变量失败：农村页面与 3D 的非实测值必须显示演示/推算来源标签')
  if (/type\s*:\s*['"]line['"]/.test(page)) throw new Error('T26-FIX-16c 不变量失败：农村页面折线必须使用 connectNulls: false 的 supLine 辅助函数')
  requireMatch(page, /一键巡检建议[\s\S]*?一键维修建议[\s\S]*?HudDeepLink to="\/biz\/order\/workorders" params=\{workParams\}/, '指挥动作只生成建议并跳转已筛选工单页')
  requireMatch(scene, /numericReading = t29supfValue[\s\S]*?pressQuality: readingQuality\(readings\.pressMPa\)[\s\S]*?暂无带来源的历史/, '3D 使用带来源的测点并声明无可信历史')
  requireMatch(model, /pressMPa: initial\.pressMPa, pressQuality: initial\.pressQuality \|\| 'missing'[\s\S]*?pivot\.visible = pressureFresh[\s\S]*?reading\(state\.pressMPa, state\.pressQuality/, '3D 缺测时隐藏压力仪表并显示缺测文本')
  requireMatch(model, /const stopped = \(\) => state\.status !== 'running'[\s\S]*?state\.pressQuality !== 'good'[\s\S]*?state\.flowQuality !== 'good'/, '缺少可信压力或流量时停止运行态动画')
  requireMatch(css, /@media \(max-width: 1440px\), \(max-height: 900px\)[\s\S]*?@media \(max-width: 980px\)[\s\S]*?@media \(max-width: 600px\)/, '窄屏工具栏与设备卡分区排布')
  requireMatch(css, /\.rural3d-toolbar button \{[^}]*?min-height: 40px/, '工具栏按钮保持最小点击高度')
  requireMatch(css, /\.rural3d-header, \.rural3d-toolbar, \.rural3d-data, \.rural3d-device-card \{[^}]*?pointer-events: auto/, 'HUD 操作区域恢复指针事件')
  requireMatch(css, /@media \(max-width: 1440px\), \(max-height: 900px\)[\s\S]*?\.rural3d-toolbar \{[^}]*?overflow-x: auto/, '窄屏工具栏使用横向滚动')
  return 'T26-FIX-16c：农村供水可信来源、缺测原因、绑定表差与 3D 缺测检查通过' + (handler && api ? '（含后端源静态断言）' : '（后端源未挂载，已跳过后端源静态断言）')
}

async function checkT26Fix17d() {
  const read = path => readFile(join(root, path), 'utf8')
  const panel = await read('src/pages/drainage/P5BPanel.jsx')
  const requireMatch = (source, pattern, label) => {
    if (!pattern.test(source)) throw new Error('T26-FIX-17d 不变量失败：' + label)
  }
  requireMatch(panel, /const provenanceName = source =>/, '前端按来源显示角标')
  requireMatch(panel, /measured: '实测'.*business: '业务记录'.*estimated: '估算'.*simulated: '演示数据'/, '来源类别展示名称')
  requireMatch(panel, /meta\?\.observedAt && '数据时间 ' \+ fmtIso\(meta\.observedAt\)/, '来源说明展示数据时间')
  requireMatch(panel, /<Provenance meta=\{k\.provenance\} \/>/, '灌区态势指标显示来源角标')
  requireMatch(panel, /<Provenance meta=\{row\.provenance\?\.\[key\]\} \/>/, '态势字段显示来源角标')
  requireMatch(panel, /当前权限范围暂无已登记的防汛物资业务记录/, '物资业务记录为空时显示空态')
  requireMatch(panel, /HudDeepLink to={businessLink}/, '空态和分组提供业务系统深链')
  requireMatch(panel, /灌区台账待接入/, '灌区演示态势不伪装成正式业务台账')
  return 'T26-FIX-17d：灌区指标可追溯、物资业务态势与空态深链检查通过'
}

async function checkT26Fix15c() {
  const read = path => readFile(join(root, path), 'utf8')
  const [project, api, dashboard] = await Promise.all([
    read('src/pages/hydro/Project.jsx'),
    read('src/pages/hydro/api.js'),
    read('src/pages/hydro/Y11Dashboard.jsx'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-15c 不变量失败：' + label) }
  requireMatch(project, /hydApi\.y11\(\)[\s\S]*mode === 'project' \? left : <Y11Left state=\{y11\} \/>/, '工程页接入独立河湖态势视图')
  requireMatch(api, /http\.get\('\/hydro\/project\/y11'\)/, '前端 Y11 请求路径')
  requireMatch(dashboard, /data\?\.typeDistribution[\s\S]*data\?\.overdueList[\s\S]*data\?\.riskBySection[\s\S]*data\?\.riskByOwner[\s\S]*data\?\.trend/, '视图读取类型、逾期、河段、河长和趋势聚合')
  requireMatch(dashboard, /data\?\.source === 'demo'[\s\S]*data\?\.quality === 'demo'[\s\S]*演示数据/, '演示数据来源与质量标识可见')
  for (const label of ['四乱存量', '河长巡查问题', '逾期未销号', '河段风险', '责任河长', '演示数据', '/biz/safety/hazards']) {
    if (!dashboard.includes(label)) throw new Error('T26-FIX-15c 不变量失败：缺少前端态势或业务深链：' + label)
  }
  return 'T26-FIX-15c：Y11 视图、聚合字段、演示标识与业务深链检查通过'
}

try {
  process.stdout.write('质检通过：' + await checkT26Fix15c() + '\n')
} catch (error) {
  process.stderr.write('质检失败：' + error.message + '\n')
  process.exitCode = 1
}

async function checkT26Fix17e() {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, scene] = await Promise.all([
    read('src/pages/hydro/F2Flood.jsx'),
    read('src/pages/hydro/flood3d/FloodRouting3D.jsx'),
  ])
  const requireText = (text, snippet, label) => {
    if (!text.includes(snippet)) throw new Error('T26-FIX-17e 不变量失败：' + label)
  }
  const requireMatch = (text, pattern, label) => {
    if (!pattern.test(text)) throw new Error('T26-FIX-17e 不变量失败：' + label)
  }
  requireText(page, "/hydro/flood/model-result", '洪水演进页面读取模型结果接口')
  for (const field of ['d.modelName', 'd.version', 'd.calculatedAt', 'd.assessment']) {
    requireText(page, field, '洪水演进页模型契约字段 ' + field)
  }
  requireMatch(page, /input\.source[\s\S]*input\.quality[\s\S]*input\.at/, '模型输入显示来源、质量和时间')
  requireMatch(page, /input\.quality !== 'observed'[\s\S]*演示数据/, '非实测输入显示演示数据角标')
  requireText(page, '公式演示口径', '公式预警和方案与模型结果分开展示')
  requireMatch(scene, /profileData\?\.modelName[\s\S]*profileData\?\.calculatedAt[\s\S]*profileData\?\.assessment/, '三维标题显示模型、版本、计算时刻和考核口径')
  for (const field of ['profileData?.sections', 's.level', 's.flow', 'section.uncertainty']) {
    requireText(scene, field, '三维演进模型断面字段 ' + field)
  }
  requireMatch(scene, /sections\.length < 2[\s\S]*profileData\?\.reason/, '缺少模型断面时展示原因')
  if (/forecast\.map/.test(scene)) throw new Error('T26-FIX-17e 不变量失败：三维模型实算断面不得被公式外推数组替换')
  requireMatch(scene, /mountProgressive\(tasks[\s\S]*onePerFrame: true/, '三维场景继续逐帧渐进装配')
  return 'T26-FIX-17e：F2 模型结果展示、演示输入标记与三维数据源检查通过'
}

async function checkT26Fix17c() {
  // Frontend checks must also work when only frontend/ is mounted in Docker.
  const read = path => readFile(join(root, path), 'utf8')
  const [qualityUi, rain, levee, f1, f2Levee, routes] = await Promise.all([
    'src/pages/hydro/hydro_quality.jsx',
    'src/pages/hydro/Rain.jsx',
    'src/pages/hydro/Levee.jsx',
    'src/pages/hydro/f1.jsx',
    'src/pages/hydro/F2Levee.jsx',
    'src/pages/hydro/index.js',
  ].map(read))
  const requireText = (text, snippet, label) => {
    if (!text.includes(snippet)) throw new Error('T26-FIX-17c 不变量失败：' + label)
  }
  requireText(qualityUi, "meta.source !== 'measured'", '所有非实测来源均显示演示标识')
  requireText(qualityUi, '演示数据', '非实测数据角标')
  requireText(qualityUi, "good: '正常', stale: '过期', missing: '缺测'", '质量状态完整映射')
  requireText(qualityUi, '采集/生成时间', '页面采集时间展示')
  requireText(qualityUi, 'displayTime(meta.collectedAt)', '统一采集时间字段')
  requireText(qualityUi, "mode: 'exercise'", '演练模式请求')
  requireText(qualityUi, '演练确认', '前端演练确认按钮')
  requireText(qualityUi, 'busy || !canExercise', '演练入口遵守权限')
  requireText(qualityUi, 'launchBlockReason', '服务端拦截原因可见')
  requireText(qualityUi, 'createPortal', '沉浸视图仍显示演示边界')
  for (const endpoint of ['/hydro/reservoir/overview', '/hydro/flood/overview', '/hydro/project/safety']) {
    requireText(routes, endpoint, endpoint + '共享质量提示')
  }
  requireText(f1, 'HydroDataQuality value={block}', 'F1 到报质量展示')
  requireText(f1, 'HydroDataQuality value={feat.storageMeta}', '曲线缺失时库容质量可见')
  requireText(f1, 'HydroDataQuality value={feat.rainCapMeta}', '纳雨能力缺测质量可见')
  requireText(f1, 'HydroDataQuality value={meta}', '安全监测点质量展示')
  requireText(rain, 'HydroDataQuality value={d}', '雨情页面质量标识')
  requireText(levee, 'HydroDataQuality value={d}', '堤防页面质量标识')
  requireText(f2Levee, '演示数据', '四预页演示输入标识')
  requireText(qualityUi, 'HydroEmergencyExercise key={endpoint} compact overview={query.data}', '防汛页保留演练入口')
  return 'T26-FIX-17c：演示来源、采集时间/质量、F1 到报与应急演练入口检查通过'
}

async function checkT26Fix13i() {
  const read = path => readFile(join(root, path), 'utf8')
  const [engine, page, world] = await Promise.all([
    read('src/components/twin3d/TwinEngine.js'),
    read('src/pages/hydro/dam3d/ReservoirDam3D.jsx'),
    read('src/pages/hydro/dam3d/ReservoirDamWorld.js'),
  ])
  const requireText = (source, snippet, label) => { if (!source.includes(snippet)) throw new Error('T26-FIX-13i 不变量失败：' + label) }
  for (const marker of ['fix13i-engine-pause', 'fix13i-engine-resume', 'fix13i-engine-quality-start', 'fix13i-engine-quality-end', 'fix13i-engine-dpr-unchanged', 'fix13i-engine-dpr-change-start', 'fix13i-engine-dpr-change-end', 'fix13i-engine-first-frame-start', 'fix13i-engine-first-frame-tick-end', 'fix13i-engine-first-frame-labels-end', 'fix13i-engine-first-render-start', 'fix13i-engine-first-render-end', 'fix13i-engine-first-frame-end']) requireText(engine, marker, 'TwinEngine 缺少引擎帧/暂停边界 ' + marker)
  for (const marker of ['fix13i-reservoir-ready-callback-start', 'fix13i-reservoir-render-budget-end', 'fix13i-reservoir-resize-queued', 'fix13i-reservoir-resize-start', 'fix13i-reservoir-resize-buffer', 'fix13i-reservoir-resize-end', 'fix13i-reservoir-world-init-start', 'fix13i-reservoir-world-init-end', 'fix13i-reservoir-world-build-sync-end', 'fix13i-reservoir-layout-commit', 'fix13i-browser-longtask', 'fix13i-reservoir-ui-render']) requireText(page, marker, 'ReservoirDam3D 缺少 React 或就绪分段计时 ' + marker)
  if (!page.includes('mountWorld(value, worldPropsRef.current, reservoirIdRef.current)') || page.includes('setEngine(value)')) throw new Error('T26-FIX-13i 不变量失败：world 必须在引擎就绪回调内启动，避免等待状态重渲染')
  if (!page.includes('observer.observe({ type: \'longtask\', buffered: true })') || !page.includes('<Profiler id="reservoir-dam-ui"')) throw new Error('T26-FIX-13i 不变量失败：缺少浏览器长任务与 React 子树耗时记录')
  const propsEffect = page.indexOf('useEffect(() => {\n    const value = engineRef.current')
  const longTaskEffect = page.indexOf('useEffect(() => {\n    if (new URLSearchParams(window.location.search).get(\'debug3d\') !== \'1\') return undefined')
  if (propsEffect < 0 || longTaskEffect <= propsEffect) throw new Error('T26-FIX-13i 不变量失败：水库 world props 同步必须独立于 debug3d 开关')
  for (const marker of ['fix13i-prewarm-selection', 'fix13i-placeholder-visible', 'fix13i-placeholder-idle-prewarm-start', 'fix13i-placeholder-idle-prewarm-end']) requireText(world, marker, 'ReservoirDamWorld 缺少延后预热边界 ' + marker)
  const reveal = world.indexOf('this.root.visible = true', world.indexOf('createSceneLoader(this.engine, this.root, [placeholderTask]'))
  const idleCallback = world.indexOf('const startDetails = () => {', reveal)
  const warm = world.indexOf("prepareReservoirLowGpuPrograms(this.engine, this.root, this.diagnostics, 'reservoir-placeholder', 1)", idleCallback)
  const idle = world.indexOf('scheduleReservoirIdle(startDetails)', warm)
  if (reveal < 0 || idleCallback < reveal || warm < idleCallback || idle < warm) throw new Error('T26-FIX-13i 不变量失败：占位场景必须先显示，再在空闲回调中只预热最便宜代表材质')
  requireText(page, 'window.requestIdleCallback(resize, { timeout: 250 })', '低显卡 drawing buffer 调整移入可合并的空闲任务')
  requireText(page, 'canvas.width !== bufferWidth || canvas.height !== bufferHeight', '相同绘图尺寸不重复分配 drawing buffer')
  requireText(page, "engine.pause('reservoir-buffer-resize')", '缓冲区调整期间暂停渲染以避免 GPU 任务争抢')
  if (page.includes('engine.renderer.setPixelRatio')) throw new Error('T26-FIX-13i 不变量失败：页面不再与 TwinEngine 争抢 lowGpu DPR')
  requireText(world, 'const map = source?.map || source?.emissiveMap || null', '无贴图材质不再被强加 1×1 sRGB 贴图')
  requireText(world, 'new THREE.MeshBasicMaterial({ color: 0xffffff, vertexColors: true', 'lowGpu 占位材质使用无贴图的基础着色器')
  requireText(world, 'forceSinglePass: side === THREE.DoubleSide', 'lowGpu 双面材质在透明或外壳透视时只生成一次 shader pass')
  requireText(world, 'if (this.engine.lowGpu) this.placeholderMaterials = simplifyLowGpuPlaceholder(placeholder)', '整个首屏占位场景统一使用简化材质')
  requireText(world, 'maxVariants = Infinity', '预热器允许限制代表变体数量')
  requireText(world, 'if (object?.isObject3D) object.visible = true', '真实模型预热完成或失败后都恢复可见')
  requireText(world, "this.engine.resume('reservoir-placeholder-idle-prewarm')", '销毁或切换水库时释放占位预热暂停')
  return 'T26-FIX-13i：首开 React 阻塞诊断、同步路径前移、低显卡占位材质与空闲预热检查通过'
}

async function checkT26Fix17g() {
  const read = path => readFile(join(root, path), 'utf8')
  const [registry, page, api] = await Promise.all([
    read('src/pages/registry.js'),
    read('src/pages/crossdomain/Crossdomain.jsx'),
    read('src/pages/crossdomain/api.js'),
  ])
  const requireMatch = (text, pattern, label) => { if (!pattern.test(text)) throw new Error('T26-FIX-17g 不变量失败：' + label) }
  requireMatch(registry, /cockpit\['\/cockpit\/crossdomain'\] = React\.lazy\(\(\) => import\('\.\/crossdomain\/Crossdomain\.jsx'\)\)/, '登记跨域态势页面路由')
  requireMatch(page, /useMap3D[\s\S]*Map3D/, '使用项目 Map3D 地图底座')
  requireMatch(page, /供水调度[\s\S]*排水调度/, '提供供水与排水驾驶舱跳转')
  const summaryJump = /navigate\((?:item|order)\.domain === 'supply' \? '\/supply\/dispatch' : '\/drainage\/dispatch'\)/g
  if ((page.match(summaryJump) || []).length !== 2) throw new Error('T26-FIX-17g 不变量失败：告警与调度摘要都跳转到对应驾驶舱')
  const navigationTargets = [...page.matchAll(/navigate\(([^)]*)\)/g)].map(match => match[1].trim())
  const isCockpitTarget = target => /^'\/(?:supply|drainage)\/dispatch'$/.test(target) || /^(?:item|order|selectedNode)\.domain === 'supply' \? '\/supply\/dispatch' : '\/drainage\/dispatch'$/.test(target)
  if (!navigationTargets.length || navigationTargets.some(target => !isCockpitTarget(target))) throw new Error('T26-FIX-17g 不变量失败：一键跳转仅可进入供水或排水态势/指挥驾驶舱')
  if (/<form\b|\/(?:biz\/order\/dispatch|biz\/work\/alarms)/i.test(page)) throw new Error('T26-FIX-17g 不变量失败：跨域页面不得加入填报、台账或审批入口')
  requireMatch(page, /当前组织范围暂无厂站或管网数据/, '空数据时显示空态')
  requireMatch(page, /供水演示[\s\S]*数据源：|供水为 ext_seed 演示数据/, '标识演示数据来源')
  requireMatch(api, /http\.get\('\/crossdomain\/overview', \{ signal \}\)/, '读取跨域只读总览 API')
  return 'T26-FIX-17g：跨域页面路由、地图、跳转、空态与数据来源检查通过'
}

async function checkT26Fix16d() {
  const read = path => readFile(join(root, path), 'utf8')
  const [rural, api, video, page3d, css, routes, ruralRoutes, legacy] = await Promise.all([
    read('src/pages/rural/Rural.jsx'),
    read('src/pages/rural/api.js'),
    read('src/pages/rural/RuralVideoPopup.jsx'),
    read('src/pages/rural/rural3d/RuralStation3D.jsx'),
    read('src/pages/rural/rural3d/rural3d.css'),
    read('src/pages/drainage/index.js'),
    read('src/pages/rural/index.js'),
    read('src/pages/drainage/Rural.jsx').catch(() => ''),
  ])
  const requireText = (text, snippet, label) => { if (!text.includes(snippet)) throw new Error('T26-FIX-16d 不变量失败：' + label) }
  requireText(api, 'faultsSla', '页面仍调用扩展故障复盘接口')
  requireText(api, '/rural/faults/sla', '故障复盘 API 地址保持有效')
  requireText(rural, '演示数据', '页面醒目标注演示数据')
  requireText(rural, "meta?.quality === 'missing' ? null : value", '缺测值不以零显示')
  requireText(rural, '修复中位数 P50', '页面展示 R06 P50')
  requireText(rural, '修复 P90', '页面展示 R06 P90')
  requireText(rural, 'slaTrend', '页面提供 R06 趋势分组')
  requireText(rural, 'row.openExcluded', 'R06 分组显示未恢复剔除数量')
  requireText(rural, 'sla.data?.byVendor', 'R06 页面读取运维单位统计')
  requireText(rural, 'trendGroup?.trend', 'R06 按故障类型和运维单位切换月趋势')
  requireText(rural, 'connectNulls: false', '曲线缺测值断线显示')
  requireText(video, '事件记录缺测', '视频事件展示缺测态')
  requireText(video, '演示数据', '视频弹窗标注演示数据')
  requireText(page3d, 'dataMeta?.quality', '3D 展示数据质量')
  requireText(page3d, 'r3d-demo-badge', '3D 醒目标注演示数据')
  requireText(page3d, 'Object.assign(frameState, currentRef.current)', '3D 每帧复用状态对象')
  requireText(css, '@media(max-width:1440px),(max-height:900px)', '覆盖 1440×900 HUD 布局')
  requireText(css, 'grid-template-areas:"head head" "demo demo" "views controls" ". data" "storm storm"', '工具栏和数据卡使用独立布局区域')
  if (routes.includes("import('./Rural.jsx')") || routes.includes("'/drainage/rural':")) throw new Error('T26-FIX-16d 不变量失败：排水模块仍重复注册农污页')
  requireText(ruralRoutes, "'/drainage/rural':", '农污模块是唯一 /drainage/rural 来源')
  if (legacy) throw new Error('T26-FIX-16d 不变量失败：旧农污 shadow 仍然存在')
  return 'T26-FIX-16d：农污数据质量、R06 复盘、唯一页面来源与 3D HUD 布局检查通过'
}

async function checkT26Fix18a() {
  const flood = await readFile(join(root, 'src/pages/drainage/Flood.jsx'), 'utf8')
  const requireText = (snippet, label) => {
    if (!flood.includes(snippet)) throw new Error('T26-FIX-18a 不变量失败：' + label)
  }
  requireText('rg.data?.rain_quality', '防汛页读取雨量质量字段')
  requireText('rainQuality?.valid_rate', '显示雨量有效率')
  requireText('rainQuality?.source', '显示雨量来源')
  requireText('rainQuality?.stale', '标识陈旧雨量')
  return 'T26-FIX-18a：防汛页雨量有效率、来源和陈旧标识检查通过'
}

async function checkT26Fix16a() {
  const read = path => readFile(join(root, path), 'utf8')
  const [dispatch, quality, balance, sim, left, right, bottom, normalize, page] = await Promise.all([
    '../backend/internal/handler/ext_drainage_dispatch.go',
    '../backend/internal/handler/ext_drainage_dispatch_quality.go',
    '../backend/internal/handler/ext_drainage_dispatch_balance.go',
    '../backend/internal/handler/ext_drainage_dispatch_sim.go',
    'src/pages/drainage/dispatch/LeftColumn.jsx',
    'src/pages/drainage/dispatch/RightColumn.jsx',
    'src/pages/drainage/dispatch/BottomBar.jsx',
    'src/pages/drainage/dispatch/normalize.js',
    'src/pages/drainage/Dispatch.jsx',
  ].map(read))
  const requireText = (text, snippet, label) => { if (!text.includes(snippet)) throw new Error('T26-FIX-16a 不变量失败：' + label) }
  requireText(quality, 'D01:load>=85 AND level>=3.2 AND storage<=20 AND rain>=5', 'D01 四约束合取规则')
  requireText(quality, 'item.Status = item.Quality', 'D01 缺测与过期状态区分')
  requireText(left, 'd.constraintCheck.map(check', 'D01 逐厂约束项完整展示')
  requireText(left, 'statusText(item.status)', 'D01 约束超限、缺测和过期状态展示')
  requireText(left, 'qualityTag(item.quality)', 'D01 实测或推算质量展示')
  requireText(dispatch, 'drPlantLedgerEdges(ids)', '厂间边由可见台账管段产生')
  requireText(dispatch, 'interplant_transfer', '有依据厂间边进入拓扑')
  requireText(dispatch, '未生成厂间边或调水路线（X25）', '无跨厂管段时说明未关联原因')
  requireText(sim, 'links := h.drPlantLedgerEdges(ids)', '模拟只使用权限范围内的台账互联边')
  if (!/Measures\s+map\[string\]dispDataMeta/.test(dispatch)) throw new Error('T26-FIX-16a 不变量失败：平衡逐项携带来源和时间覆盖')
  requireText(balance, 'dispMeta(', '平衡计算时间覆盖率')
  requireText(balance, 'dispStorageLevelCoverage(stations, levelPoints, from, now)', '调蓄水位按监测读数统计时间覆盖')
  requireText(balance, 'dispFluxFromMatchedSeries(values["cod_in"], inflow, 1', 'COD 通量只用同小时匹配流量')
  requireText(balance, 'dispFluxFromMatchedSeries(values["nh3_in"], inflow, 1', '氨氮通量只用同小时匹配流量')
  requireText(balance, 'no_segment_cod_monitoring', 'COD 未监测片区和提升断面显示缺测')
  requireText(balance, 'no_segment_nh3_monitoring', '氨氮未监测片区和提升断面显示缺测')
  requireText(balance, 'no_river_cod_monitoring', '排河 COD 无测点显示缺测')
  requireText(balance, 'no_river_nh3_monitoring', '排河氨氮无测点显示缺测')
  requireText(bottom, 'volumeQuality', '平衡页展示流量来源质量')
  requireText(bottom, 'codQuality', '平衡页展示 COD 质量')
  requireText(bottom, 'nh3Quality', '平衡页展示氨氮质量')
  requireText(bottom, '逐厂来源与时间覆盖率', '平衡页逐厂展示来源与时间覆盖')
  requireText(quality, 'sig.ModeSource, sig.ModeQuality = mode, value.source, value.quality', '泵站模式优先使用上报质量')
  requireText(quality, 'rule:status+level+rain', '泵站模式推算回退有来源标记')
  requireText(sim, 'drSimSeriesGroups', '串联泵站分组函数')
  requireText(sim, 'SeriesKey: seriesGroups[s.ID]', '泵站同开使用拓扑连通组')
  requireText(sim, 'for _, last := range stationAt[next]', '串联分组保留同井多泵站并沿管段连通')
  requireText(sim, 'return leftHours > rightHours', '泵组减载优先选择累计运行时长较长的泵')
  requireText(sim, 'drSimPumpUnitCuts', '泵组减载按单台累计运行时长分配')
  requireText(sim, '按累计运行时长优先降载', '泵组均衡规则说明累计运行时长')
  requireText(quality, 'CurveSource', '调蓄曲线来源显式标注')
  requireText(quality, 'curve.Source, curve.Quality = "mixed", "estimated"', '混合来源曲线保守标记为推算')
  requireText(dispatch, 'LevelCoverage.Percent', '站点水位关联覆盖率输出')
  requireText(dispatch, 'LevelQuality string', '站点液位质量单独呈现')
  requireText(quality, 'drCurveVolume(curve.Points', '总览复用调蓄曲线换算函数')
  requireText(sim, 'drCurveVolume(curveAt[s.ID]', '模拟复用调蓄曲线换算函数')
  requireText(sim, 'drCurveVolume(pool.Curve', '预降和调蓄动作复用调蓄曲线')
  requireText(normalize, 'interplant: d.interplant', '前端保留互联可用状态')
  requireText(normalize, 'curveSource: text(p.curveSource', '前端保留曲线来源')
  requireText(normalize, 'levelQuality: text(p.levelQuality', '前端保留水位质量')
  requireText(normalize, 'levelCoverage: storageObj.levelCoverage', '前端保留水位关联覆盖')
  requireText(right, '触发约束：{s.triggers', '建议卡显示实际触发项')
  requireText(right, 's.conditions.map', '建议卡显示 D01 全约束核对')
  requireText(left, '设备上报', '页面标注运行模式的上报来源')
  requireText(page, 'topo.data?.interplant?.note', '拓扑无边原因在页面可见')
  return 'T26-FIX-16a：D01、X25、D04/D05、X22/X23 与 X26/X28 检查通过'
}

// T29：各并行任务只在 scripts/t29/ 下新增 <编号>.check.mjs（default 导出 async ({ root, readFile, join }) => string，失败时 throw），
// 不再改上面的调用链，避免并发合入冲突。
async function runT29Checks() {
  const dir = join(root, 'scripts', 't29')
  let names = []
  try { names = (await readdir(dir)).filter(n => n.endsWith('.check.mjs')).sort() } catch { return 'T29 检查 0 项' }
  const out = []
  for (const n of names) {
    try {
      const m = await import(new URL('./t29/' + n, import.meta.url).href)
      out.push(await m.default({ root, readFile, join }))
    } catch (e) {
      errors.push('scripts/t29/' + n + '：' + (e?.message || String(e)).slice(0, 300))
    }
  }
  return 'T29 检查 ' + names.length + ' 项：' + out.join('；')
}
