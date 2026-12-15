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
  return '已检查 ' + files.length + ' 个源文件；' + await checkPump3d() + '；' + await checkT26Fix9() + '；' + await checkT26Fix13() + '；' + await checkT26Fix13b() + '；' + await checkT26Fix12() + '；' + await checkT26Fix12d() + '；' + await checkT26Fix12e()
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
  for (const [name, source, budget] of [['调度', dispatch, 1], ['堤防', levee, 2], ['水库', world, 2]]) {
    requireMatch(source, new RegExp('LOW_GPU_PROGRAM_BUDGET = ' + budget), name + '软件渲染程序预算')
    requireMatch(source, /function lowGpuMaterial\(source, engine[\s\S]*?new THREE\.MeshLambertMaterial\([\s\S]*?vertexColors: true[\s\S]*?transparent: true/, name + '软件渲染统一网格材质特征')
    requireMatch(source, /if \(!engine\.lowGpu \|\| !root\) return root/, name + '只在低显卡路径规范化材质')
    requireMatch(source, /window\.setTimeout\(resolve, 0\)/, name + '装配任务间宏任务让出')
    requireMatch(source, /mountProgressive\([\s\S]*?onePerFrame: true/, name + '按帧渐进装配')
  }
  requireMatch(dispatch, /engine\.mountProgressive\(tasks, \{ onePerFrame: true/, '调度场景接入渐进装配')
  requireMatch(dispatch, /useMemo\(\(\) => JSON\.stringify\(\[[\s\S]*?item\.load[\s\S]*?item\.overflowing/, '调度签名只序列化渲染字段')
  requireMatch(levee, /createLowGpuClipProbe\(engine, engine\.clipPlaneX\)/, '堤防预热剖切程序')
  requireMatch(world, /createLowGpuClipProbe\(this\.engine, this\.engine\.clipPlaneY\)/, '水库预热剖切程序')
  requireMatch(gate, /const lowGpu = !!opts\.lowGpu[\s\S]*?lowGpu \? new THREE\.Points[\s\S]*?: new THREE\.InstancedMesh/, '水库低显卡粒子使用统一网格路径且硬件路径保留实例质量')
  requireMatch(engine, /for \(let offset = 0; offset < samples\.length; offset \+= 1\)[\s\S]*?this\.lowGpu && !await this\._waitForLowGpuCompileSlot\(\)[\s\S]*?await new Promise\(resolve => this\.lowGpu \? setTimeout\(resolve, 0\) : requestAnimationFrame\(resolve\)\)/, '每个着色器程序独立预热并让出主线程')
  return 'T26-FIX-13b：低显卡材质预算、剖切预热、宏任务让出与渐进装配检查通过'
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
