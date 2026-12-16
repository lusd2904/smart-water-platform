// T29-L05：水利板块 5 屏大屏布局整理静态检查（右栏收窄与分页、三道防线收敛、copilot 安全区与防溢流）。
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = msg => { throw new Error('T29-L05：' + msg) }
  const [hydroCss, f1Css, f1Jsx, qualityJsx, project, rain, reservoir, levee, flood, f2Flood] = await Promise.all([
    'src/pages/hydro/hydro.css',
    'src/pages/hydro/f1.css',
    'src/pages/hydro/f1.jsx',
    'src/pages/hydro/hydro_quality.jsx',
    'src/pages/hydro/Project.jsx',
    'src/pages/hydro/Rain.jsx',
    'src/pages/hydro/Reservoir.jsx',
    'src/pages/hydro/Levee.jsx',
    'src/pages/hydro/Flood.jsx',
    'src/pages/hydro/F2Flood.jsx',
  ].map(read))

  // 1. 工程页右栏收窄至统一 404px 并采用标签分页，把主舞台还给地图
  if (/760px|hyd-prj-wide/.test(hydroCss + project)) fail('Project 仍残留 760px 宽右栏样式')
  if (!hydroCss.includes('--hyd-col-w: 404px') || !project.includes('const HUD_COL_W = 404')) fail('Project 未统一为 404px 侧栏宽度')
  if (!project.includes('hyd-prj-tabs') || !project.includes("setRightTab('safety')")) fail('Project 右栏缺少大坝鉴定/监测超极值分页')
  if (!project.includes('pad: [200, 450, 100, 450]')) fail('Project 地图视野适配仍按宽右栏预留过多右侧边距')

  // 2. 水雨情三道防线收敛为紧凑摘要卡 + 按需展开明细
  if (!/function F1Defense[\s\S]*useState\(false\)/.test(f1Jsx)) fail('F1Defense 默认未收起缺报明细')
  if (!f1Jsx.includes('展开明细') || !f1Jsx.includes('收起明细')) fail('F1Defense 缺少按需展开/收起明细开关')
  if (!f1Jsx.includes('hyd-f1-def-card') || !f1Jsx.includes('HydroDataQuality value={block}')) fail('F1Defense 缺少紧凑摘要卡或到报质量标注')

  // 3. 5 屏统一右栏宽度与 copilot 安全区避让
  for (const [name, src] of [['Rain', rain], ['Reservoir', reservoir], ['Levee', levee]]) {
    if (!src.includes('const HUD_COL_W = 404')) fail(name + ' 侧栏宽度未统一为 404px')
    if (!src.includes('hyd-hud-layer')) fail(name + ' 未复用共享 hyd-hud-layer 样式')
  }
  if (!flood.includes('404px') || /460px/.test(flood)) fail('Flood 右栏未统一为 404px')
  if (!f2Flood.includes('404px')) fail('F2Flood 右栏未统一为 404px')
  if (!reservoir.includes("useState('reservoir')")) fail('Reservoir 未收敛图表标签页以腾出左栏空间')

  // 4. copilot 安全区变量引用、防溢出及质检浮条位置收敛
  if (!hydroCss.includes('bottom: calc(var(--hud-copilot-safe-h, 60px) + 14px)')) fail('暴雨推演条未使用 copilot 安全区高度变量避让')
  if (!hydroCss.includes('var(--hud-copilot-safe-w, 200px)')) fail('暴雨推演条未引用 copilot 安全区宽度变量')
  if (!/\.hyd-3d-stage\s*\{[^}]*var\(--hud-copilot-safe-h, 60px\)/.test(hydroCss)) fail('3D 舞台未使用 copilot 安全区高度变量')
  if (!/\.hud-stage-fg\s+\.p5b-launch\s*\{[^}]*var\(--hud-copilot-safe-h, 60px\)/.test(hydroCss)) fail('工程页 P5B 启动条未使用 copilot 安全区变量')
  if (!/\.hyd-flood-scope\s*\{[^}]*padding-bottom:\s*var\(--hud-copilot-safe-h, 60px\)[^}]*overflow:\s*hidden/.test(hydroCss)) fail('Flood 容器未预留 copilot 安全区或未禁止页面级溢出')
  if (/\.hyd-quality-overlay\s*\{[^}]*bottom:\s*62px/.test(f1Css)) fail('质量浮条仍在 bottom: 62px 遮挡底部控件或面板')
  if (!/\.hyd-quality-overlay\s*\{[^}]*top:\s*82px/.test(f1Css) || !qualityJsx.includes("document.querySelector('.screen-fit')")) fail('质量浮条未停靠到顶栏副导航右侧空白区')

  return 'T29-L05：水利 5 屏侧栏收窄、三道防线收敛、排版统一及 copilot 安全区避让检查通过'
}
