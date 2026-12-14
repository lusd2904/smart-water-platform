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
  return '已检查 ' + files.length + ' 个源文件；' + await checkPump3d() + '；' + await checkT26Fix9() + '；' + await checkT26Fix13() + '；' + await checkT26Fix13b()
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
  requireMatch(engine, /compileAsync\(batch, this\.camera, this\.scene\)/, '渐进着色器预热')
  requireMatch(engine, /const previous = new Set\(root\.children\)[\s\S]*const additions = root\.children\.filter/, '按新增顶层对象识别渐进挂载')
  requireMatch(engine, /_applyMountedState\(additions\)[\s\S]*prepareMaterials\(child, item\.name\)/, '保留新增对象子树状态与材质预热')
  requireMatch(engine, /if \(!this\.lowGpu\) this\._createEnvironment\(\)/, '装配前确定硬件环境贴图')
  requireMatch(engine, /if \(this\.disposed \|\| this\.lowGpu \|\| this\.scene\.environment\) return/, '软件渲染稳定使用无环境贴图变体')
  requireMatch(engine, /const room = new RoomEnvironment\(\), cube = new THREE\.WebGLCubeRenderTarget\(128/, '硬件环境贴图保持现有分辨率')
  requireMatch(engine, /this\.lowGpu \? 2 : 16/, '材质预热分帧')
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
  requireMatch(engine, /this\.lowGpu \? 2 : 16[\s\S]*?await new Promise\(resolve => requestAnimationFrame\(resolve\)\)/, '着色器批次之间让出动画帧')
  return 'T26-FIX-13b：低显卡材质预算、剖切预热、宏任务让出与渐进装配检查通过'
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
