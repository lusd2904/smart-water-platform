// T29-FLU：驾驶舱只传建议，DR3 业务页承载唯一启动单生命周期。
export default async function ({ root, readFile, join }) {
  const t29fluRead = path => readFile(join(root, path), 'utf8')
  const [t29fluFlood, t29fluAPI, t29fluOps, t29fluBackend, t29fluRoutes, t29fluLegacy] = await Promise.all([
    'src/pages/drainage/Flood.jsx', 'src/pages/drainage/api.js', 'src/pages/biz/FloodLaunchOps.jsx',
    '../backend/internal/handler/ext_drainage_flood.go', '../backend/internal/handler/ext_drainage_flood_t29flu.go', '../backend/internal/handler/ext_drainage.go',
  ].map(t29fluRead))
  const t29fluNeed = (text, snippet, label) => { if (!text.includes(snippet)) throw new Error('T29-FLU：' + label) }
  if (/dapi\.floodLaunch(?:Update)?\s*\(/.test(t29fluFlood)) throw new Error('T29-FLU：驾驶舱不得写启动单')
  if (/floodLaunch(?:Update)?\s*:/.test(t29fluAPI)) throw new Error('T29-FLU：排水接口层不得保留启动单写接口')
  t29fluNeed(t29fluFlood, "to='/biz/safety/flood-launch' params={t29fluLaunchParams(a.p.level)}", '生成待办必须深链至业务表单')
  for (const field of ['level: lv', 'reason: t29fluReason', 'gridRunId:', 'rainMm:', 'hours:']) t29fluNeed(t29fluFlood, field, '建议缺少参数 ' + field)
  for (const snippet of ["biz.get('/drainage/flood/launches')", "biz.post('/drainage/flood/launches'", "http.patch('/biz/drainage/flood/launches/'", "biz.get('/drainage/flood/grid-result'", "biz.get('/drainage/flood/ops')", "biz.post('/drainage/flood/deploys/'", "'/check-in'", "can('safety.flood.edit')", 'canTriggerRealPlan', 't29fluCanCheckIn', 'item.evidence']) t29fluNeed(t29fluOps, snippet, '业务页缺少新契约 ' + snippet)
  if (t29fluOps.includes('/safety/flood/launches')) throw new Error('T29-FLU：业务页仍调用 B1 旧契约')
  t29fluNeed(t29fluOps, 'new URLSearchParams(t29fluQuery)', '业务页未随深链变化更新预填')
  for (const field of ['level', 'reason', 'gridRunId', 'rainMm', 'hours']) t29fluNeed(t29fluOps, "t29fluParams.get('" + field + "')", '预填缺少 ' + field)
  t29fluNeed(t29fluAPI, "floodLaunches: () => http.get('/drainage/flood/launches')", '驾驶舱列表应保持只读')
  for (const name of ['drFloodLaunches', 'drFloodLaunchUpdate']) {
    const body = t29fluLegacy.match(new RegExp('func \\(h \\*H\\) ' + name + '\\(c \\*gin.Context\\) \\{([^}]+)\\}'))?.[1] || ''
    t29fluNeed(body, name === 'drFloodLaunches' ? 'h.t29dr3BizFloodLaunches(c)' : 'h.t29dr3BizFloodLaunchUpdate(c)', '旧入口必须复用 DR3 ' + name)
  }
  t29fluNeed(t29fluRoutes, 'AddRoutes(', '新增接口必须单独注册')
  t29fluNeed(t29fluRoutes, 'bizMenuGuard("safety")', '网格与布防读取必须守卫菜单权限')
  t29fluNeed(t29fluBackend, 'bizNeed(t29fluFloodPermission)', '新建与签到须使用统一权限')
  t29fluNeed(t29fluBackend, 'bizCheckBtn(c, t29fluFloodPermission)', '流转须使用统一权限')
  t29fluNeed(t29fluRoutes, '"safety.flood.edit"', '统一权限码错误')
  return 'T29-FLU：只读驾驶舱深链、五参数预填、DR3 网格证据/启动流转/签到与旧入口复用检查通过'
}
