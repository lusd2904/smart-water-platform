// T29-L02：供水 6 屏大屏布局约束（禁止整体缩放、面板内部滚动、1440/1080 越界修复与 Copilot 安全区避让）。
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = message => { throw new Error('T29-L02：' + message) }

  const [source, leak, secondary, quality, dispatch, rural, css, stage3d] = await Promise.all([
    'src/pages/supply/Source.jsx',
    'src/pages/supply/Leak.jsx',
    'src/pages/supply/Secondary.jsx',
    'src/pages/supply/Quality.jsx',
    'src/pages/supply/Dispatch.jsx',
    'src/pages/supply/RuralSupply.jsx',
    'src/pages/supply/supply.css',
    'src/pages/supply/stage3d.jsx',
  ].map(read))

  const pages = [
    ['Source.jsx', source],
    ['Leak.jsx', leak],
    ['Secondary.jsx', secondary],
    ['Quality.jsx', quality],
    ['Dispatch.jsx', dispatch],
    ['RuralSupply.jsx', rural],
  ]
  for (const [name, text] of pages) {
    if (!text.includes('sup-l02-stage')) fail(name + ' 未接入 sup-l02-stage 布局约束')
  }

  // 1. 禁止整体缩放 + 视口锁高 + 1440x900 响应式收窄
  if (!css.includes('.screen-fit:has(.sup-l02-stage)') || !css.includes('transform: none !important')) {
    fail('supply.css 未对目标供水页禁用 .screen-fit 整体缩放')
  }
  if (!/\.sup-ce\.sup-l02-stage\s*\{[^}]*height:\s*100%[^}]*overflow:\s*hidden/s.test(css)) {
    fail('C/E 范式舞台未锁定视口高度与页面级溢出')
  }
  if (!/@media\s*\(max-width:\s*1600px\)[\s\S]*width:\s*340px\s*!important/.test(css)) {
    fail('缺少 1440x900 窄屏左右栏 340px 响应式约束')
  }

  // 2. Source 页高度/溢出约束（消除 sup-cards b=1201 越界）
  if (!/\.sup-ce\.sup-l02-stage\s+\.sup-source-grid[\s\S]*grid-template-rows:\s*minmax\(0,\s*1\.85fr\)\s+minmax\(0,\s*1fr\)/.test(css)) {
    fail('Source 页网格未采用可收缩 minmax(0, ...) 行高约束')
  }
  if (!/\.sup-l02-stage\s+\.sup-cards[\s\S]*min-height:\s*0[\s\S]*max-height:\s*100%[\s\S]*overflow-y:\s*auto/.test(css)) {
    fail('Source 页 sup-cards 缺少面板内限高与纵向滚动约束')
  }
  if (!source.includes('className="sup-panel-cap"') || !source.includes('sup-ce sup-source-page sup-l02-stage')) {
    fail('Source 页原水/制水双视图未接入面板高度与滚动约束')
  }

  // 3. RuralSupply 页右栏高度/溢出约束（消除 hud-panel b=1126 / hud-panel-h b=1185 越界）
  if (/<HudPanel title=\{cur \? `\$\{cur\.name\} · 档案与指标`[^}]*flex="none"/.test(rural) ||
      /<HudPanel title="农村站绑定进出水表差"[^}]*flex="none"/.test(rural)) {
    fail('RuralSupply 右栏前两个面板仍使用 flex="none"，会挤出第三面板导致底边越界')
  }
  if (!rural.includes('className="sup-rural-kv" flex={1.35}') ||
      !rural.includes('className="sup-rural-kv" flex={0.95}') ||
      !rural.includes('className="sup-rural-chart-panel" flex={1}')) {
    fail('RuralSupply 右栏三面板未配置比例收缩与内部滚动样式')
  }
  if (!/\.hud-stage-fg:has\(\.sup-l02-stage\)\s+\.hud-col\s*>\s*\.hud-panel\s*>\s*\.hud-panel-b\s*\{[^}]*min-height:\s*0[^}]*overflow-y:\s*auto/s.test(css)) {
    fail('A 范式左右栏面板正文缺少内部纵向滚动约束')
  }

  // 4. Leak / Secondary 移除底部居中遮挡图标，Dispatch / Quality 统一栏宽与可收缩栅格
  for (const [name, text] of [['Source.jsx', source], ['Leak.jsx', leak], ['Secondary.jsx', secondary]]) {
    if (/<P5BPanel\b(?![^>]*\bcompact\b)[^>]*>/.test(text)) {
      fail(name + ' 仍有非 compact 的底部悬浮 P5BPanel 遮挡地图')
    }
  }
  if (!dispatch.includes('sup-disp-grid') || !css.includes('minmax(0, 1fr) minmax(0, 1fr) 410px')) {
    fail('Dispatch 页未统一 410px 右栏宽度与可收缩网格')
  }
  if (!quality.includes('sup-quality-grid') || !stage3d.includes('mapBottom')) {
    fail('Quality 页或 SupStage3D 缺少统一布局参数')
  }

  // 5. Copilot 安全区变量引用
  if (!css.includes('var(--hud-copilot-safe-h, 60px)')) {
    fail('supply.css 缺少 var(--hud-copilot-safe-h, 60px) 安全区避让')
  }
  for (const [name, text] of [['Leak.jsx', leak], ['Secondary.jsx', secondary], ['RuralSupply.jsx', rural]]) {
    if (!text.includes('var(--hud-copilot-safe-h, 60px)')) {
      fail(name + ' 三维安全舞台未引用 var(--hud-copilot-safe-h, 60px)')
    }
  }

  return 'T29-L02：供水 6 屏布局约束、source/rural-supply 溢出控制与 copilot 安全区避让检查通过'
}
