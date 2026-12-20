// 业务系统（/biz）菜单注册表（T22-0）：门户卡片、BizApp 侧栏与路由、导航分组共用这一份。
// - 组 code 与后端 ext_biz.go 的 bizMenus 一致，顺序也一致（/api/biz/me 按 bizMenus 顺序返回 menus）
// - section：侧栏与门户按「日常办理 / 资产与安全 / 管理 / 平台」4 段展示
// - icon 为侧栏 SVG 图标名（components/hud/Icon.jsx 的 PATHS；T23 起不再用字符图标），pic 为门户卡片图标（pages/portal/icons.jsx 中的名字）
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
  equip: lazy(() => import('./Equip')),
  safety: lazy(() => import('./Safety')),
  assess: lazy(() => import('./Assess')),
  hydro: lazy(() => import('./HydroMatrixOps')),
  project: lazy(() => import('./ProjectLifecycle')),
  finance: lazy(() => import('./FinanceAssessOps')),
  config: lazy(() => import('./Config')),
  system: lazy(() => import('./System')),
  data: lazy(() => import('./Data')),
  iot: lazy(() => import('./iot')),
}

const s = (code, name, x) => ({ code, name, ...x })
const wip = (code, name, from) => ({ code, name, wip: true, from })

export const BIZ_MENUS = [
  // ---------------- 日常办理
  { code: 'work', name: '我的工作', icon: 'checkSq', pic: 'layout', section: 'daily', desc: '工作台、待办、预警处置、消息中心',
    subs: [s('home', '工作台'), s('command-hub', '全域待办指挥中心', { page: lazy(() => import('./UnifiedCommandHub')) }), s('alarms', '预警处置'),
      s('cockpit-cmds', '驾驶舱指挥台账', { page: lazy(() => import('./work/CockpitCmds')), from: '驾驶舱智能控制 / 防汛响应 / AI 视觉处置' }),
      s('board', '工单看板'), s('messages', '消息中心')] },
  { code: 'report', name: '运行填报', icon: 'clipboard', pic: 'flask', section: 'daily', desc: '化验录入、专业LIMS、电子交接班、排污许可与执行报告、运行日报、巡检与农污',
    subs: [s('lab', '化验录入'), s('lims', '专业 LIMS 实验室', { page: lazy(() => import('./LimsLab')) }),
      s('handover', '生产电子交接班', { page: lazy(() => import('./ShiftHandover')) }),
      s('env-permit', '排污许可与执行报告', { page: lazy(() => import('./EnvPermitOps')) }),
      s('daily', '运行日报'), s('monthly', '运行月报'), s('inspect', '巡检记录'),
      s('rural', '农污抽检', { from: '排水 › 农污（抽检登记）' }), s('fault', '故障登记', { from: '排水 › 农污（故障登记）' })] },
  { code: 'order', name: '工单任务', icon: 'wrench', pic: 'tool', section: 'daily', desc: '工单流转、DMA水平衡与爆管、表务二供、调度指令与方案',
    subs: [s('workorders', '工单中心'), s('tasks', '任务中心'), s('overdue', '超时督办'), s('templates', '周期任务模板'),
      s('leak', '漏损工单', { from: '供水 › 管网漏损（漏损工单）' }),
      s('supply-dma', 'DMA 水平衡与爆管关阀', { page: lazy(() => import('./SupplyDmaOps')) }),
      s('supply-meter', '大表强检与二供清洗', { page: lazy(() => import('./SupplyMeterSecOps')) }),
      s('dispatch', '调度指令台账', { from: '供水调度 / 排水一体化调度（指令台账）' }),
      s('dispatch-plans', '调度方案管理', { page: lazy(() => import('./DispatchPlans')), from: '排水一体化调度（方案编制/会签/审批/启用）' })] },
  // ---------------- 资产与安全
  { code: 'equip', name: '设备资产', icon: 'cpu', pic: 'pump', section: 'asset', desc: '设备台账、大中小修预算决算、备品备件、巡检计划、特检锁票',
    subs: [s('ledger', '设备台账'), s('overhaul', '大中小修与特检锁票', { page: lazy(() => import('./EamOverhaulOps')) }), s('spares', '备品备件'),
      s('inspect', '巡检计划'), s('maint', '维保计划与报修', { page: lazy(() => import('./MaintPlanPanel')) }), s('bom', '设备 BOM')] },
  { code: 'safety', name: '安全应急', icon: 'shield', pic: 'shield', section: 'asset', desc: '隐患排查治理、八大作业票硬门禁、培训消防围栏SOS、危化品、外勤清疏与防汛复盘',
    subs: [s('hazards', '隐患排查治理'),
      s('hse-permits', '八大危险作业票与历史票', { page: lazy(() => import('./HsePermitsOps')) }),
      s('protect', '培训、消防与围栏 SOS', { page: lazy(() => import('./SafetyProtectOps')) }),
      s('chemicals', '危化品台账'), s('plans', '应急预案库'),
      s('levee', '堤防险情'),
      s('flood-launch', '防汛启动单', { page: lazy(() => import('./FloodLaunchOps')), from: '排水 › 防汛排涝（启动单）' }),
      s('field-flood', '外勤清疏与防汛复盘', { page: lazy(() => import('./FieldFloodOps')) })] },
  { code: 'archive', name: '档案台账', icon: 'folder', pic: 'house', section: 'asset', desc: '排水户档案、一管一档质检、CCTV修复、排口整治、管网GIS质检、工程图纸与数字化移交',
    subs: [s('household', '排水户档案', { from: '排水 › 排水户' }),
      s('drainage-cctv', '一管一档与 CCTV 修复', { page: lazy(() => import('./DrainageCctvOps')) }),
      s('drainage-permit', '排水许可执法与排口整治', { page: lazy(() => import('./DrainagePermitOps')) }),
      s('pipe-gis', '管网 GIS 画像与 CSV 质检', { page: lazy(() => import('./PipeGisQuality')) }),
      s('doc-handover', '工程图纸与数字化移交', { page: lazy(() => import('./DocHandoverOps')) })] },
  { code: 'hydro', name: '水利四预与水库', icon: 'wave', pic: 'hydro', section: 'asset', desc: '现代化水库矩阵、三类坝限运、防洪调度令与山洪叫应',
    subs: [s('matrix', '水库矩阵与安全鉴定', { page: lazy(() => import('./HydroMatrixOps')) }),
      s('flood', '调度令与山洪叫应', { page: lazy(() => import('./HydroFloodOps')) })] },
  // ---------------- 管理
  { code: 'material', name: '物资采购', icon: 'box', pic: 'report', section: 'manage', desc: '出入库、污泥五联单、药剂四维核销、采购审批与供应商',
    subs: [s('stock', '库存台账'), s('txns', '出入库流水'),
      s('sludge', '污泥五联单', { page: lazy(() => import('./SludgeManifest')) }),
      s('chem-reconcile', '药剂四维核销与领料', { page: lazy(() => import('./ChemReconcile')) }),
      s('purchase', '采购申请'), s('suppliers', '供应商档案')] },
  { code: 'assess', name: '人员考核', icon: 'users', pic: 'user', section: 'manage', desc: '人员档案、班组排班、证书、外委合同、月度考核',
    subs: [s('staff', '人员档案'), s('shifts', '班组排班'),
      s('certs', '证书管理'),
      s('contract-rural', '外委合同、扣款与农水考核', { page: lazy(() => import('./AssessContractRural')) }),
      s('indicators', '考核指标'), s('score', '月度考核')] },
  { code: 'public', name: '公众服务', icon: 'headset', pic: 'chat', section: 'manage', desc: '供水营业 CIS 与 96xxx 热线、报装接水、诉求受理、信息公开',
    subs: [s('supply-cis', '供水营业与 96xxx 热线', { page: lazy(() => import('./SupplyCisOps')) }),
      s('appeal', '诉求受理', { from: '公众服务 › 公众诉求' }), s('disclose', '信息公开', { from: '公众服务 › 信息公开' }),
      s('openday', '开放日', { from: '公众服务 › 开放日' })] },
  { code: 'project', name: '工程建设与转固', icon: 'building', pic: 'plant', section: 'manage', desc: '涉水工程立项、变更超概预警、进度款与竣工一键转固',
    subs: [s('lifecycle', '工程立项、变更与转固', { page: lazy(() => import('./ProjectLifecycle')) })] },
  { code: 'finance', name: '集团业财与绩效', icon: 'money', pic: 'trend', section: 'manage', desc: '按效水费结算、峰谷电费对账、多表绩效取数、PM扫描、双碳核算与绿电核销',
    subs: [s('ops', '按效结算、电费与 PM 扫描', { page: lazy(() => import('./FinanceAssessOps')) }),
      s('carbon', '双碳核算与绿电核销', { page: lazy(() => import('./CarbonEnergyOps')) })] },
  // ---------------- 平台
  { code: 'data', name: '数据治理', icon: 'db', pic: 'db', section: 'platform', desc: '数据集成、资产血缘影响、质量调度与月报锁、指标版本、共享运维',
    subs: [s('integration', '数据集成'), s('asset', '数据资产'),
      s('quality', '数据质量'), s('metric', '指标语义'),
      s('lineage-lock', '血缘影响、质量调度与月报锁', { page: lazy(() => import('./DataGovernancePro')) }),
      s('share', '数据共享'), s('ops', '数据运维')] },
  { code: 'iot', name: '物联网', icon: 'cpu', pic: 'pump', section: 'platform', desc: '多协议网关解析、告警风暴抑制、物模型、设备、映射与三个率',
    subs: [s('overview', '接入总览'), s('gateway', '多协议网关与风暴抑制', { page: lazy(() => import('./IotGatewayOps')) }),
      s('product', '产品物模型'), s('device', '设备'), s('bind', '点位映射')] },
  { code: 'config', name: '基础配置', icon: 'sliders', pic: 'ai', section: 'platform', desc: '表单、流程、报表模板、AI 知识 RAG 切片审签与智能生成',
    subs: [s('forms', '表单设计'), s('flows', '流程配置'), s('reports', '报表模板'),
      s('dispatch-rules', '调度规则维护', { page: lazy(() => import('./DispatchRules')) }),
      s('ai-models', 'AI 模型与知识'),
      s('ai-collab', 'RAG 切片与 AI 审签协同', { page: lazy(() => import('./AiKnowledgeCollab')) }),
      s('ai-report', 'AI 智能报表'),
      s('ai-page', 'AI 页面生成')] },
  { code: 'system', name: '系统管理', icon: 'settings', pic: 'gear', section: 'platform', desc: '用户、角色权限、安全审计',
    subs: [s('users', '用户管理'), s('roles', '角色权限'), s('audit', '安全审计')] },
]

export const bizMenu = code => BIZ_MENUS.find(m => m.code === code)
export const bizSub = (code, sub) => bizMenu(code)?.subs.find(x => x.code === sub)

// 旧子菜单平滑重定向（T47-04 菜单收口）：保留额外 query 参数（如 ?id=12），缺省 tab 由目标补齐
export const SUB_REDIRECTS = {
  'safety/permits': '/biz/safety/hse-permits?tab=legacy',
  'assess/contracts': '/biz/assess/contract-rural?tab=contracts',
}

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
