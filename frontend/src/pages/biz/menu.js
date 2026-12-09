// 业务系统（/biz）菜单注册表（T22-0）：门户卡片、BizApp 侧栏与路由、导航分组共用这一份。
// - 组 code 与后端 ext_biz.go 的 bizMenus 一致，顺序也一致（/api/biz/me 按 bizMenus 顺序返回 menus）
// - section：侧栏与门户按「日常办理 / 资产与安全 / 管理 / 平台」4 段展示
// - icon 为侧栏字符图标，pic 为门户卡片图标（pages/portal/icons.jsx 中的名字）
// - 子页 { code, name, page?, wip?, from? }：
//     page  该子页的懒加载组件；不填则交给组级组件 GROUP_PAGES[组 code]（组件内按 sub 分发）
//     wip   T22 迁入中，显示「建设中」占位；from 记录来源（驾驶舱哪一页拆出来的）
//   T22-1~4 各自把负责的子页去掉 wip、填上 page（或在组级组件里处理），互不冲突
import { lazy } from 'react'

export const SECTIONS = [
  { code: 'daily', name: '日常办理' },
  { code: 'asset', name: '资产与安全' },
  { code: 'manage', name: '管理' },
  { code: 'platform', name: '平台' },
]

// 组级组件：按 sub 渲染（原 7 组）
export const GROUP_PAGES = {
  work: lazy(() => import('./Work')),
  report: lazy(() => import('./Report')),
  order: lazy(() => import('./Order')),
  archive: lazy(() => import('./Archive')), // T22-3
  public: lazy(() => import('./Public')), // T22-3
  material: lazy(() => import('./Material')),
  assess: lazy(() => import('./Assess')),
  config: lazy(() => import('./Config')),
  system: lazy(() => import('./System')),
}

const s = (code, name, x) => ({ code, name, ...x })
const wip = (code, name, from) => ({ code, name, wip: true, from })

export const BIZ_MENUS = [
  // ---------------- 日常办理
  { code: 'work', name: '我的工作', icon: '☑', pic: 'layout', section: 'daily', desc: '工作台、待办、预警处置、消息中心',
    subs: [s('home', '工作台'), s('messages', '消息中心')] },
  { code: 'report', name: '运行填报', icon: '✎', pic: 'flask', section: 'daily', desc: '化验录入、运行日报、巡检、农污抽检与故障登记',
    subs: [s('lab', '化验录入'), s('daily', '运行日报'), s('inspect', '巡检记录'),
      s('rural', '农污抽检', { from: '排水 › 农污（抽检登记）' }), s('fault', '故障登记', { from: '排水 › 农污（故障登记）' })] },
  { code: 'order', name: '工单任务', icon: '⚙', pic: 'tool', section: 'daily', desc: '工单流转、任务中心、超时督办、漏损工单、调度指令',
    subs: [s('workorders', '工单中心'), s('tasks', '任务中心'), s('overdue', '超时督办'), s('templates', '周期任务模板'),
      s('leak', '漏损工单', { from: '供水 › 管网漏损（漏损工单）' }), s('dispatch', '调度指令台账', { from: '供水调度 / 排水一体化调度（指令台账）' })] },
  // ---------------- 资产与安全
  { code: 'equip', name: '设备资产', icon: '◈', pic: 'pump', section: 'asset', desc: '设备台账、备品备件、巡检计划、设备 BOM',
    subs: [wip('ledger', '设备台账', '污水厂 › 设备运维（设备台账）'), wip('spares', '备品备件', '污水厂 › 设备运维（备品备件出入库）'),
      wip('inspect', '巡检计划', '污水厂 › 设备运维（巡检计划）'), wip('bom', '设备 BOM', '污水厂 › 设备运维（设备 BOM）')] },
  { code: 'safety', name: '安全应急', icon: '⚠', pic: 'shield', section: 'asset', desc: '隐患排查治理、作业票、危化品、应急预案、堤防险情',
    subs: [wip('hazards', '隐患排查治理', '污水厂 › 安全应急、集团 › 安全监管（隐患闭环）'),
      wip('permits', '有限空间/危险作业票', '污水厂 › 安全应急、集团 › 安全监管（作业票）'),
      wip('chemicals', '危化品台账', '集团 › 安全监管（危化品台账）'), wip('plans', '应急预案库', '污水厂 › 安全应急（应急预案库）'),
      wip('levee', '堤防险情', '水利 › 堤防河湖（险情上报与处置）')] },
  { code: 'archive', name: '档案台账', icon: '▦', pic: 'house', section: 'asset', desc: '排水户档案与排水许可、到期提醒',
    subs: [s('household', '排水户档案', { from: '排水 › 排水户' })] },
  // ---------------- 管理
  { code: 'material', name: '物资采购', icon: '▤', pic: 'report', section: 'manage', desc: '出入库、库存预警、采购审批、供应商',
    subs: [s('stock', '库存台账'), s('txns', '出入库流水'), s('purchase', '采购申请'), s('suppliers', '供应商档案')] },
  { code: 'assess', name: '人员考核', icon: '★', pic: 'user', section: 'manage', desc: '人员档案、班组排班、证书、外委合同、月度考核',
    subs: [wip('staff', '人员档案', '污水厂 › 人员档案'), wip('shifts', '班组排班', '污水厂 › 人员档案（排班）'),
      wip('certs', '证书管理', '污水厂 › 人员档案（证书临期）'),
      s('contracts', '外委合同'), s('indicators', '考核指标'), s('score', '月度考核')] },
  { code: 'public', name: '公众服务', icon: '☏', pic: 'chat', section: 'manage', desc: '诉求受理与转办、信息公开、开放日',
    subs: [s('appeal', '诉求受理', { from: '公众服务 › 公众诉求' }), s('disclose', '信息公开', { from: '公众服务 › 信息公开' }),
      s('openday', '开放日', { from: '公众服务 › 开放日' })] },
  // ---------------- 平台
  { code: 'data', name: '数据治理', icon: '◫', pic: 'db', section: 'platform', desc: '数据集成、资产、质量整改、指标语义、共享审批、运维',
    subs: [wip('integration', '数据集成', '数据中台 › 数据集成'), wip('asset', '数据资产', '数据中台 › 数据资产'),
      wip('quality', '数据质量', '数据中台 › 数据质量'), wip('metric', '指标语义', '数据中台 › 指标语义'),
      wip('share', '数据共享', '数据中台 › 数据共享'), wip('ops', '数据运维', '数据中台 › 数据运维')] },
  { code: 'config', name: '基础配置', icon: '⚒', pic: 'ai', section: 'platform', desc: '表单、流程、报表模板、AI 模型知识与智能生成',
    subs: [s('forms', '表单设计'), s('flows', '流程配置'), s('reports', '报表模板'),
      wip('ai-models', 'AI 模型与知识', 'AI中枢 › 模型与知识'), wip('ai-report', 'AI 智能报表', 'AI中枢 › 智能报表'),
      wip('ai-page', 'AI 页面生成', 'AI中枢 › 页面生成')] },
  { code: 'system', name: '系统管理', icon: '⚑', pic: 'gear', section: 'platform', desc: '用户、角色权限、安全审计',
    subs: [s('users', '用户管理'), s('roles', '角色权限'), s('audit', '安全审计')] },
]

export const bizMenu = code => BIZ_MENUS.find(m => m.code === code)
export const bizSub = (code, sub) => bizMenu(code)?.subs.find(x => x.code === sub)

// 驾驶舱旧地址 → 业务系统新地址（旧书签、AI 助手导航、深链接不失效；保留 ?id= 等参数）
const LEGACY = {
  '/drainage/household': '/biz/archive/household',
  '/wwtp/staff': '/biz/assess/staff',
  '/ai/models': '/biz/config/ai-models',
  '/ai/report': '/biz/config/ai-report',
  '/ai/page': '/biz/config/ai-page',
}
export function legacyTo(path) {
  if (path === '/workbench') return '/biz/work/home'
  if (LEGACY[path]) return LEGACY[path]
  const m = path.match(/^\/(data|public)(\/[\w-]+)?$/)
  return m ? `/biz/${m[1]}${m[2] || ''}` : null
}
