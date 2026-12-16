// T29-L04：污水厂板块大屏布局整理（quality/production/sludge 高度收敛、copilot 安全区变量引用及 3D 标签避让区）
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = message => { throw new Error('T29-L04：' + message) }

  const [
    hudCss,
    proCss,
    production,
    sludge,
    quality,
    qualityPro,
    qualityProCss,
    qualityT25,
    controlCss,
    equipmentCss,
    safetyCss,
    staffCss,
    twinCss,
    labelLayer,
  ] = await Promise.all([
    'src/pages/wwtp/shared/hud.css',
    'src/pages/wwtp/pro/pro.css',
    'src/pages/wwtp/production/Production.jsx',
    'src/pages/wwtp/sludge/Sludge.jsx',
    'src/pages/wwtp/quality/Quality.jsx',
    'src/pages/wwtp/quality/pro/QualityPro.jsx',
    'src/pages/wwtp/quality/pro/quality-pro.css',
    'src/pages/wwtp/quality/T25Block.jsx',
    'src/pages/wwtp/control/control.css',
    'src/pages/wwtp/equipment/equipment.css',
    'src/pages/wwtp/safety/safety.css',
    'src/pages/wwtp/staff/staff.css',
    'src/pages/wwtp/twin/twin.css',
    'src/pages/wwtp/twin3d/labelLayer.js',
  ].map(read))

  if (!/\.ww-e\{[^}]*overflow:hidden/.test(hudCss)) fail('共享 .ww-e 容器未锁定 overflow:hidden')
  if (!/\.ww-e>\.hud-kpis\{[^}]*min-height:96px/.test(hudCss)) fail('共享 .ww-e>.hud-kpis 未保护最小高度 96px')

  if (!/\.ww-pro-page\{[^}]*overflow:hidden/.test(proCss)) fail('pro.css .ww-pro-page 仍允许舞台级溢出')
  if (!proCss.includes('var(--hud-copilot-safe-h, 60px)')) fail('pro.css .ww-pro-network 未避让 copilot 安全区')

  for (const [name, src] of [['production', production], ['sludge', sludge]]) {
    if (src.includes('40px auto 300px')) fail(name + ' 仍存在挤压 KPI 行的 40px auto 300px 栅格')
    if (!src.includes('minmax(96px,auto)')) fail(name + ' 未用 minmax(96px,auto) 保护 KPI 行不被下方卡片遮挡')
    if (!src.includes('minmax(0,1fr)')) fail(name + ' 底部卡片行未收敛为 minmax(0,1fr)')
  }

  if (!quality.includes("overflow: 'hidden'")) fail('Quality.jsx 外层舞台未禁止溢出')
  if (!quality.includes('HudSeg') || !quality.includes("'overview'") || !quality.includes("'pro'") || !quality.includes("'qc'")) {
    fail('Quality.jsx 未收口为页内 tab 切换')
  }
  if (/gridTemplateRows:\s*'40px auto auto auto auto'/.test(quality)) fail('Quality.jsx 仍把全部面板堆入同一不受限网格')
  if (!/\.quality-pro\{[^}]*height:100%[^}]*overflow:hidden/.test(qualityProCss)) fail('quality-pro.css .quality-pro 未锁高防溢出')
  if (!/\.quality-pro-grid\{[^}]*min-height:0[^}]*overflow:hidden/.test(qualityProCss)) fail('quality-pro.css .quality-pro-grid 未锁高')
  if (qualityPro.includes('height={230}')) fail('QualityPro.jsx 削减率面板仍有固定 height={230} 导致越界风险')
  if (!qualityT25.includes("height: '100%'") || !qualityT25.includes("overflow: 'hidden'")) fail('quality/T25Block.jsx 未收敛进固定舞台')

  if (!/\.ctl-c\{[^}]*overflow:hidden/.test(controlCss)) fail('control.css .ctl-c 未锁定 overflow:hidden')
  if (!/\.eq-w\{[^}]*overflow:hidden/.test(equipmentCss)) fail('equipment.css .eq-w 未锁定 overflow:hidden')
  if (!equipmentCss.includes('minmax(96px,auto)')) fail('equipment.css 未保护 KPI 行高度')
  if (!safetyCss.includes('minmax(96px,auto)')) fail('safety.css 未保护 KPI 行高度')
  if (!staffCss.includes('minmax(96px,auto)')) fail('staff.css 未保护 KPI 行高度')

  if (!twinCss.includes('var(--hud-copilot-safe-h, 60px)')) fail('twin.css 底部控件与标签裁剪区未引用 copilot 安全区变量')
  if (!/\.tw-bg\s+\.t3-labels\{[^}]*clip-path:inset\(/.test(twinCss)) fail('twin.css .t3-labels 缺少安全区裁剪')

  if (!labelLayer.includes('copilotSafeBlocker')) fail('twin3d/labelLayer.js 缺少 copilotSafeBlocker 避让计算')
  if (!labelLayer.includes('--hud-copilot-safe-w') || !labelLayer.includes('--hud-copilot-safe-h')) {
    fail('twin3d/labelLayer.js 未读取 --hud-copilot-safe-w / --hud-copilot-safe-h')
  }
  if (!labelLayer.includes('.hud-copilot-bar') || !/placed\s*=\s*copilotBox\s*\?/.test(labelLayer)) {
    fail('twin3d/labelLayer.js 未将底部 copilot 胶囊安全区加入 blockers')
  }

  return 'T29-L04：污水厂大屏高度收敛、KPI 防遮挡、页内切换、copilot 安全区及 3D 标签避让检查通过'
}
