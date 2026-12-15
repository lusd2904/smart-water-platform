// T29-L06：AI 中枢五页驾驶舱锁在 1920×1080 画布内，底部让出副驾驶胶囊；
// /ai/models、/ai/report、/ai/page 是可滚动业务页，只核对其滚动容器与右侧不裁切的栅格。
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = message => { throw new Error(message) }
  const [stage, sub, pro, menu, biz, agent, ask, assistant, predict, vision] = await Promise.all([
    'src/pages/ai/ai.css',
    'src/pages/ai/subpro/subpro.css',
    'src/pages/ai/pro/pro.css',
    'src/pages/biz/menu.js',
    'src/pages/biz/biz.css',
    'src/pages/ai/Agent.jsx',
    'src/pages/ai/Ask.jsx',
    'src/pages/ai/Assistant.jsx',
    'src/pages/ai/Predict.jsx',
    'src/pages/ai/Vision.jsx',
  ].map(read))

  if (!stage.includes('padding-bottom:var(--hud-copilot-safe-h, 60px)')) fail('驾驶舱未用带回退值的副驾驶安全区')
  if (!/\.ai-stage\{[^}]*overflow:hidden/.test(stage)) fail('驾驶舱舞台未禁止页面级溢出')
  if (!/\.ai-stage\{[^}]*height:100%/.test(stage)) fail('驾驶舱舞台未锁高')
  if (!stage.includes('.subp-workspace[hidden],.ai-chat-grid[hidden]{display:none !important}')) fail('助手工作区隐藏时仍会占栅格')
  if (!/\.ai-pro-page \{[^}]*overflow: hidden/.test(pro)) fail('专业页根容器仍可撑出页面滚动条')

  const pages = [['agent', agent], ['ask', ask], ['assistant', assistant], ['predict', predict], ['vision', vision]]
  for (const [name, text] of pages) {
    if (!text.includes('ai-stage')) fail(name + ' 未套用 ai-stage')
    if (/gridTemplateRows:\s*'[^']*\bauto\s+auto\s+auto/.test(text)) fail(name + ' 仍有不受约束的三行 auto 栅格')
  }
  if (!predict.includes("gridTemplateRows: 'auto minmax(0,1.15fr) minmax(0,0.7fr) minmax(0,0.85fr)'")) fail('预测页底部矩阵仍会把舞台撑出视口')
  if (!assistant.includes('hidden={workspace !== \'duty\'}') || !assistant.includes('hidden={workspace !== \'chat\'}')) fail('助手两个工作区会同时撑高')
  if (!/\.subp-workbench\{[^}]*grid-template-rows:minmax\(0,1fr\)/.test(sub)) fail('排查向导工作台未锁行高')
  if (!/\.subp-card\{[^}]*min-height:0[^}]*overflow:auto/.test(sub)) fail('排查向导卡片未在卡片内滚动')
  if (!/\.subp-workspace\{[^}]*overflow:hidden/.test(sub)) fail('排查向导容器仍向外溢出')

  for (const route of ['/ai/models', '/ai/report', '/ai/page']) {
    if (!menu.includes("'" + route + "'")) fail(route + ' 未重定向到可滚动业务页')
  }
  if (!/\.biz-root \{[^}]*overflow-y: auto/.test(biz)) fail('业务页缺少纵向滚动容器')
  if (!biz.includes('overflow-x: hidden')) fail('业务页横向溢出未收口')
  if (!biz.includes('grid-template-columns: minmax(0, 1fr) minmax(0, 1fr)')) fail('业务双栏可能裁切右侧')
  if (!biz.includes('.biz-main { flex: 1; min-width: 0;')) fail('业务主区未允许右侧收缩')

  return 'T29-L06：五页驾驶舱锁高并让出副驾驶安全区；模型、报表、页面生成保持业务页滚动'
}
