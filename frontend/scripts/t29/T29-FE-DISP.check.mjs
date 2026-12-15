// T29-FE-DISP：规则版本、指标缺测口径与仿真说明静态契约。
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, panel, css, rightColumn] = await Promise.all([
    'src/pages/drainage/Dispatch.jsx',
    'src/pages/drainage/dispatch/DispatchMetaPanel.jsx',
    'src/pages/drainage/dispatch/dispatch-meta.css',
    'src/pages/drainage/dispatch/RightColumn.jsx',
  ].map(read))
  const requireText = (text, pattern, label) => {
    if (!pattern.test(text)) throw new Error('FE-DISP 契约缺失：' + label)
  }
  requireText(page, /DispatchMetaPanel/, '调度页接入规则与指标面板')
  requireText(panel, /\/drainage\/dispatch\/meta/, '驾驶舱元数据接口')
  requireText(panel, /\/biz\/config\/dispatch-rules/, '规则维护入口')
  requireText(panel, /ruleState\.data\?\.rule/, '读取 D1 规则摘要')
  requireText(panel, /ruleState\.data\?\.metrics/, '读取 D4 指标聚合')
  requireText(panel, /effectiveFrom[\s\S]*updater/, '当前规则生效时间和维护人')
  requireText(page, /constraintCheck/, '调度页传入当前工况约束')
  requireText(panel, /当前工况命中/, '当前工况命中项')
  requireText(panel, /inlet_hourly[\s\S]*quality_pass_rate/, 'D4 指标逐项登记')
  requireText(panel, /source：[\s\S]*isDemo：[\s\S]*asOf：/, '指标来源、演示标记和时点')
  requireText(panel, /'缺测'/, '缺测文案')
  requireText(panel, /item\.value == null \|\| item\.source === 'missing'/, '缺测值不作 0 显示')
  if (/\|\|\s*0|Number\([^)]*\)\s*\|\|\s*0|\?\?\s*0/.test(panel)) throw new Error('FE-DISP 契约失败：发现空值回填 0')
  requireText(css, /\.drh-meta-[\w-]+/, '样式限定在本页前缀')
  requireText(css, /max-width:\s*1500px/, '窄屏面板布局规则')
  requireText(rightColumn, /NoteLine note=\{sim\.data\?\.note\}/, '保留仿真口径说明')
  return 'T29-FE-DISP：D1 只读版本、D4 来源展示、缺测与仿真口径检查通过'
}
