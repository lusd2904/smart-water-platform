// T29-L07：跨域全城一张图（/cockpit/crossdomain）与农村污水驾驶舱（/drainage/rural）舞台高度收敛与底部 AI 胶囊安全区适配。
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = message => { throw new Error('T29-L07：' + message) }

  const [cdJsx, cdCss, rrJsx, rrCss] = await Promise.all([
    read('src/pages/crossdomain/Crossdomain.jsx'),
    read('src/pages/crossdomain/crossdomain.css'),
    read('src/pages/rural/Rural.jsx'),
    read('src/pages/rural/rural.css'),
  ])

  // 1. 跨域驾驶舱：全屏舞台、面板收束内滚与 --hud-copilot-safe-h 安全区避让
  if (!cdJsx.includes('cd-page hud-stage')) fail('Crossdomain 根舞台未挂载 hud-stage')
  if (!/\.screen-fit:has\(\.cd-page\)\s*\{[^}]*width:\s*100vw\s*!important[^}]*height:\s*100vh\s*!important[^}]*transform:\s*none\s*!important/.test(cdCss)) {
    fail('crossdomain.css 未解除 ScreenFit 缩放以适配 1440x900 视口')
  }
  if (!/\.cd-page[^{]*\{[^}]*overflow:\s*hidden/.test(cdCss)) fail('crossdomain.css 主舞台未禁止页面级溢出')
  if (!/\.cd-panel\s*\{[^}]*max-height:\s*calc\([^)]+\)[^}]*overflow-y:\s*auto/.test(cdCss)) {
    fail('crossdomain.css 左右悬浮栏未约束最大高度与内部纵向滚动')
  }
  for (const selector of ['.cd-center-dock', '.cd-node-card', '.cdb-line-panel']) {
    const pattern = new RegExp(selector.replace('.', '\\.') + '\\s*\\{[^}]*var\\(--hud-copilot-safe-h,\\s*60px\\)')
    if (!pattern.test(cdCss)) fail(`crossdomain.css ${selector} 未引用 var(--hud-copilot-safe-h, 60px)`)
  }
  if (!/\.cd-page\s*>\s*\.m3d-wrap\s+\.maplibregl-ctrl-bottom-right\s*\{[^}]*var\(--hud-copilot-safe-h,\s*60px\)/.test(cdCss)) {
    fail('crossdomain.css Map3D 控件未让出底部 AI 胶囊安全区')
  }

  // 2. 农村污水驾驶舱：左右栏内部滚动、中央舞台收束与 --hud-copilot-safe-h 安全区避让
  if (!rrJsx.includes("if (stageMode === '3d') return <div className=\"rr-3d-stage\"")) {
    fail('Rural.jsx 缺少独立 3D 舞台返回分支')
  }
  if (!rrJsx.includes('var(--hud-copilot-safe-h, 60px)')) {
    fail('Rural.jsx 3D 舞台未引用 var(--hud-copilot-safe-h, 60px)')
  }
  if (!rrCss.includes('.screen-fit:has(:is(.rr-mid,.rr-3d-stage)){width:100vw!important;height:100vh!important;transform:none!important}')) {
    fail('rural.css 未解除 ScreenFit 缩放以适配 1440x900 视口')
  }
  if (!/\.hud-stage-fg:has\(\.rr-mid\)\s+\.hud-col\s*\{[^}]*max-height:\s*100%[^}]*overflow:\s*hidden/.test(rrCss)) {
    fail('rural.css 左右侧栏未约束视口高度')
  }
  if (!/\.hud-stage-fg:has\(\.rr-mid\)\s+\.hud-col\s*>\s*\.hud-panel\s*>\s*\.hud-panel-b\s*\{[^}]*overflow-y:\s*auto/.test(rrCss)) {
    fail('rural.css 左右面板主体未启用内部纵向滚动')
  }
  if (!/\.rr-mid\s*\{[^}]*max-height:\s*calc\(100%\s*-\s*var\(--hud-copilot-safe-h,\s*60px\)\s*-\s*16px\)/.test(rrCss)) {
    fail('rural.css 中央舞台顶部栏未按安全区收束最大高度')
  }
  if (!/\.rr-bl\s*\{[^}]*var\(--hud-copilot-safe-h,\s*60px\)/.test(rrCss) || !/\.rr-pop\s*\{[^}]*var\(--hud-copilot-safe-h,\s*60px\)/.test(rrCss)) {
    fail('rural.css 图例或站点弹窗未引用 var(--hud-copilot-safe-h, 60px)')
  }
  if (!rrCss.includes('@media(max-width:1600px),(max-height:900px)')) {
    fail('rural.css 缺少 1440x900 媒体查询自适应规则')
  }

  return 'T29-L07：跨域与农污驾驶舱舞台高度收敛、内部滚动及底部 AI 胶囊安全区检查通过'
}
