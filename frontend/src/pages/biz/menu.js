// 业务系统（/biz）菜单注册表（T22-0 / T48 全产业链6段重组）：门户卡片、BizApp 侧栏与路由、导航分组共用这一份。
// - 组 code 与后端 ext_biz.go 的 bizMenus 一致，顺序也一致（/api/biz/me 按 bizMenus 顺序返回 menus）
// - section：侧栏与门户按「日常协同 / 供水与营销 / 排水与污水 / 水利与农村 / 资产安全与经营 / 数字中台」6 段展示
// - icon 为侧栏 SVG 图标名（components/hud/Icon.jsx 的 PATHS），pic 为门户卡片图标（pages/portal/icons.jsx 中的名字）
// - 子页 { code, name, page?, wip?, from? }：
//     page  该子页的懒加载组件；不填则交给组级组件 GROUP_PAGES[组 code]（组件内按 sub 分发）
//     wip   迁入中占位；from 记录来源
import { lazy } from 'react'

export const SECTIONS = [
  { code: 'daily', name: '日常协同' },
  { code: 'supply_cis', name: '供水与营销' },
  { code: 'drain_wwtp', name: '排水与污水' },
  { code: 'hydro_rural', name: '水利与农村' },
  { code: 'asset_biz', name: '资产安全与经营' },
  { code: 'platform', name: '数字中台' },
]

// 组级组件：按 sub 渲染
export const GROUP_PAGES = {
  work: lazy(() => import('./Work')),
  report: lazy(() => import('./Report')),
  order: lazy(() => import('./Order')),
  rural: lazy(() => import('./Report')), // T48：复用 Report.jsx 分发 sub=rural / sub=fault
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
  // ---------------- 日常协同
  { code: 'work', name: '我的工作', icon: 'checkSq', pic: 'layout', section: 'daily', desc: '工作台、待办、预警处置、消息中心',
    subs: [s('home', '工作台'), s('command-hub', '全域待办指挥中心', { page: lazy(() => import('./UnifiedCommandHub')) }), s('alarms', '预警处置'),
      s('cockpit-cmds', '驾驶舱指挥台账', { page: lazy(() => import('./work/CockpitCmds')), from: '驾驶舱智能控制 / 防汛响应 / AI 视觉处置' }),
      s('board', '工单看板'), s('messages', '消息中心')] },
  { code: 'report', name: '运行填报与合规', icon: 'clipboard', pic: 'flask', section: 'daily', desc: '化验录入、专业LIMS、电子交接班、排污许可与执行报告、三部委勾稽上报与碳资产ESG',
    subs: [s('lab', '化验录入'), s('lims', '专业 LIMS 实验室', { page: lazy(() => import('./LimsLab')) }),
      s('lims-cma', 'CMA 仪器锁与计量质控', { page: lazy(() => import('./LimsQcCmaOps')) }),
      s('handover', '生产电子交接班', { page: lazy(() => import('./ShiftHandover')) }),
      s('env-permit', '排污许可与执行报告', { page: lazy(() => import('./EnvPermitOps')) }),
      s('gov-esg', '三部委勾稽上报与碳资产ESG', { page: lazy(() => import('./GovReportEsgOps')) }),
      s('daily', '运行日报'), s('monthly', '运行月报'), s('inspect', '巡检记录')] },
  { code: 'order', name: '工单与调度', icon: 'wrench', pic: 'tool', section: 'daily', desc: '工单流转、任务督办、漏损工单、调度指令与方案管理',
    subs: [s('workorders', '工单中心'), s('tasks', '任务中心'), s('overdue', '超时督办'), s('templates', '周期任务模板'),
      s('leak', '漏损工单', { from: '供水 › 管网漏损（漏损工单）' }),
      s('dispatch', '调度指令台账', { from: '供水调度 / 排水一体化调度（指令台账）' }),
      s('dispatch-plans', '调度方案管理', { page: lazy(() => import('./DispatchPlans')), from: '排水一体化调度（方案编制/会签/审批/启用）' })] },
  // ---------------- 供水与营销（T48）
  { code: 'supply', name: '供水生产与管网', icon: 'drop', pic: 'water', section: 'supply_cis', desc: '制水生产与GB 5749质控、极速报装与二供洗消大表强检、管网阀门与DMA及爆管关阀仿真',
    subs: [s('plant', '制水生产与 GB 5749 质控', { page: lazy(() => import('./SupplyPlantOps')) }),
      s('install-sec', '极速报装、二供洗消与大表强检', { page: lazy(() => import('./SupplyInstallSecOps')) }),
      s('valve-sim', '管网阀门、DMA 与爆管仿真', { page: lazy(() => import('./SupplyValveSimOps')) }),
      s('hydraulic-dq', '在线水力模型与分质直饮水', { page: lazy(() => import('./SupplyHydraulicOps')) }),
      s('water-quality-deep', '原水联调、余氯水龄与自适应加药', { page: lazy(() => import('./SupplyWaterQualityDeepOps')) }),
      s('burst-dma-takeover', '爆管关阀、五级DMA与二供移交', { page: lazy(() => import('./SupplyBurstDmaTakeoverOps')) }),
      s('water-loss-pmz', 'PMZ 压力管理与 FAVAD 降漏', { page: lazy(() => import('./WaterLossPmzOps')) }),
      s('source-protect', '水源地保护与污染应急', { page: lazy(() => import('./WaterSourceProtectOps')) }),
      s('desalination', '海水淡化 SWRO 能效与排海', { page: lazy(() => import('./DesalinationSwroOps')) }),
      s('direct-drink', '管道直饮水站运营与批件', { page: lazy(() => import('./DirectDrinkStationOps')) }),
      s('smart-valve', '调流调压阀、消火栓与水锤', { page: lazy(() => import('./SmartValveHydrantOps')) })] },
  { code: 'cis', name: '营销营业与表务', icon: 'money', pic: 'report', section: 'supply_cis', desc: '阶梯水价账单收缴、欠费停复水审批、反窃水稽查、JJG 162 表务与 96xxx 热线',
    subs: [s('billing', '阶梯水价、账单与停复水', { page: lazy(() => import('./CisBillingOps')) }),
      s('audit-meter', '反窃水稽查与 JJG 162 表务', { page: lazy(() => import('./CisAuditMeterOps')) }),
      s('hotline', '营业户档与 96xxx 热线', { page: lazy(() => import('./SupplyCisOps')) }),
      s('einvoice-clearing', '数电票、银企清分与调价听证', { page: lazy(() => import('./CisEinvoiceClearingOps')) }),
      s('key-customer', '大客户定额加价与节水授牌', { page: lazy(() => import('./KeyCustomerWaterOps')) }),
      s('smart-meter', '远传水表生命周期与换表', { page: lazy(() => import('./SmartMeterLifecycleOps')) }),
      s('water-tariff', '水价成本监审、听证与补贴', { page: lazy(() => import('./WaterTariffCostOps')) })] },
  // ---------------- 排水与污水（T48）
  { code: 'wwtp', name: '污水运营与再生水', icon: 'factory', pic: 'plant', section: 'drain_wwtp', desc: '污水月度生产计划、工艺变更、HJ 355 校准、工业纳管加价、膜系统 CIP、污泥资源化与再生水',
    subs: [s('process-plan', '生产计划、工艺变更与 HJ 355', { page: lazy(() => import('./WwtpProcessPlanOps')) }),
      s('ind-membrane', '工业纳管加价与膜系统CIP', { page: lazy(() => import('./WwtpIndMembraneOps')) }),
      s('sludge-resource', '污泥五联单与干基资源化结算', { page: lazy(() => import('./SludgeResourceOps')) }),
      s('reclaimed', '再生水（中水）产供销运营', { page: lazy(() => import('./ReclaimedWaterOps')) }),
      s('mpc-shock', '精准曝气MPC、进水冲击与CHP平衡', { page: lazy(() => import('./WwtpMpcShockOps')) }),
      s('reclaim-net', '工业园区再生水专网退水', { page: lazy(() => import('./ReclaimIndustrialOps')) }),
      s('odor-env', '除臭除味与厂界环保门禁', { page: lazy(() => import('./OdorControlEnvOps')) }),
      s('biosolids', '污泥热干化焚烧与灰渣处置', { page: lazy(() => import('./BiosolidsThermalOps')) })] },
  { code: 'drainage', name: '排水养护与水环境', icon: 'pipe', pic: 'drain', section: 'drain_wwtp', desc: '管网清淤、第三方施工保护、厂网泵闸河暴雨联调、雨污混错接、调蓄池黑臭河道、CCTV 修复与 GIS 质检',
    subs: [s('maint-env', '管网清淤、施工保护与黑臭河道', { page: lazy(() => import('./DrainageMaintEnvOps')) }),
      s('joint-dispatch', '厂网泵闸河暴雨联调推演', { page: lazy(() => import('./DrainJointDispatchOps')) }),
      s('cctv', '一管一档与 CCTV 修复', { page: lazy(() => import('./DrainageCctvOps')) }),
      s('permit', '排水许可执法与排口整治', { page: lazy(() => import('./DrainagePermitOps')) }),
      s('pipe-gis', '管网 GIS 画像与 CSV 质检', { page: lazy(() => import('./PipeGisQuality')) }),
      s('gas-cso', '井下气体联锁与CSO初雨调蓄', { page: lazy(() => import('./DrainGasMpcOps')) }),
      s('sponge-carbon', '海绵LID、指纹溯源与零碳MRV', { page: lazy(() => import('./DrainSpongeZeroCarbonOps')) }),
      s('dredge-sludge', '河湖库清淤与资源化利用', { page: lazy(() => import('./DredgeSludgeOps')) }),
      s('sponge-flood', '海绵年径流归档与积水点销号', { page: lazy(() => import('./SpongeFloodPointOps')) })] },
  // ---------------- 水利与农村（T48）
  { code: 'hydro', name: '水利四预与资源', icon: 'wave', pic: 'hydro', section: 'hydro_rural', desc: '水库矩阵、防洪调度令、山洪叫应、大坝安全监测联控、取水权生态基流与河湖长闸泵维养',
    subs: [s('matrix', '水库矩阵与安全鉴定', { page: lazy(() => import('./HydroMatrixOps')) }),
      s('flood', '调度令与山洪叫应', { page: lazy(() => import('./HydroFloodOps')) }),
      s('dam-monitor', '大坝堤防安全监测与险情联控', { page: lazy(() => import('./HydroDamMonitorOps')) }),
      s('resources', '取水权、生态基流与河湖长闸泵', { page: lazy(() => import('./HydroResourceOps')) }),
      s('three-lines', '三道防线预报、新安江与白蚁巡查', { page: lazy(() => import('./HydroModelThreeLinesOps')) }),
      s('water-right', '水资源双控、水权交易与县域农水', { page: lazy(() => import('./HydroWaterRightOps')) }),
      s('basin-enforce', '四乱执法、灌区奖补与水保', { page: lazy(() => import('./HydroBasinEnforcementOps')) }),
      s('eco-dispatch-rural', '水生态联动、预案复盘与村级补贴', { page: lazy(() => import('./HydroEcoDispatchRuralOps')) }),
      s('hydro-gate', '灌区排涝泵闸自动化调度', { page: lazy(() => import('./HydroGateAutoOps')) }),
      s('algae-eco', '蓝藻水华预警与生态补水', { page: lazy(() => import('./WatershedAlgaeEcoOps')) }),
      s('groundwater', '地下水井群限采与回灌', { page: lazy(() => import('./GroundwaterWellOps')) }),
      s('flood-reservoir', '防汛腾库预泄与泄洪叫应', { page: lazy(() => import('./FloodReservoirOps')) })] },
  { code: 'rural', name: '农村供排运维', icon: 'home', pic: 'village', section: 'hydro_rural', desc: '农村供排一站一档、水费收缴长效管护、季节性启停报备与农污抽检故障登记',
    subs: [s('ops', '一站一档、水费收缴与季节启停', { page: lazy(() => import('./RuralWaterOps')) }),
      s('county-manage', '县域网格管护与维修基金', { page: lazy(() => import('./RuralCountyManageOps')) }),
      s('rural', '农污抽检登记', { from: '排水 › 农污（抽检登记）' }),
      s('fault', '农污故障登记', { from: '排水 › 农污（故障登记）' })] },
  // ---------------- 资产安全与经营
  { code: 'equip', name: '设备资产', icon: 'cpu', pic: 'pump', section: 'asset_biz', desc: '设备台账、固定资产折旧与RCM油液、大中小修预算决算、备品备件、巡检计划、特检锁票',
    subs: [s('ledger', '设备台账'), s('overhaul', '大中小修与特检锁票', { page: lazy(() => import('./EamOverhaulOps')) }),
      s('asset-rcm', '固定资产折旧与RCM油液', { page: lazy(() => import('./EamAssetRcmOps')) }),
      s('cbm-lcc', 'CBM状态检修与ISO 55000全寿命', { page: lazy(() => import('./EamCbmIsoLifecycleOps')) }),
      s('smart-fleet', '抢修泵车调度与油耗审计', { page: lazy(() => import('./FleetPumpTruckOps')) }),
      s('pump-health', '泵组风机健康与PdM检修', { page: lazy(() => import('./PumpHealthPdmOps')) }), s('spares', '备品备件'),
      s('inspect', '巡检计划'), s('maint', '维保计划与报修', { page: lazy(() => import('./MaintPlanPanel')) }), s('bom', '设备 BOM')] },
  { code: 'safety', name: '安全应急', icon: 'shield', pic: 'shield', section: 'asset_biz', desc: '隐患排查治理、LEC四色双重预防、八大作业票、电气两票与应急演练、培训消防围栏SOS、危化品与防汛',
    subs: [s('hazards', '隐患排查治理'),
      s('dual-prevent', 'LEC四色双重预防与标准化', { page: lazy(() => import('./SafetyDualPreventOps')) }),
      s('hse-permits', '八大危险作业票与历史票', { page: lazy(() => import('./HsePermitsOps')) }),
      s('two-tickets', '电气两票与应急演练', { page: lazy(() => import('./SafetyTwoTicketsDrillOps')) }),
      s('protect', '培训、消防与围栏 SOS', { page: lazy(() => import('./SafetyProtectOps')) }),
      s('site-hse-std', '危大工程监测与安全标准化一级', { page: lazy(() => import('./SiteDangerHseStdOps')) }),
      s('chemicals', '危化品台账'), s('plans', '应急预案库'),
      s('flood-launch', '防汛启动单', { page: lazy(() => import('./FloodLaunchOps')), from: '排水 › 防汛排涝（启动单）' }),
      s('field-flood', '外勤清疏与防汛复盘', { page: lazy(() => import('./FieldFloodOps')) }),
      s('emergency-cmd', '应急总指挥与跨厂物资调拨', { page: lazy(() => import('./EmergencyCommandOps')) }),
      s('water-safety', '反恐安防、危废偏差与舆情', { page: lazy(() => import('./WaterSafetySecurityOps')) })] },
  { code: 'archive', name: '档案台账', icon: 'folder', pic: 'house', section: 'asset_biz', desc: '排水户档案、工程图纸与数字化移交档案库',
    subs: [s('household', '排水户档案', { from: '排水 › 排水户' }),
      s('doc-handover', '工程图纸与数字化移交', { page: lazy(() => import('./DocHandoverOps')) })] },
  { code: 'material', name: '物资采购', icon: 'box', pic: 'report', section: 'asset_biz', desc: '库存台账、出入库、药剂四维核销、招采评分矩阵、供应商ABCD分级与药剂VMI智补',
    subs: [s('stock', '库存台账'), s('txns', '出入库流水'),
      s('chem-reconcile', '药剂四维核销与领料', { page: lazy(() => import('./ChemReconcile')) }),
      s('scm-bidding', '招采评分、供应商ABCD与VMI智补', { page: lazy(() => import('./ScmBiddingVmiOps')) }),
      s('vmi-bidding', '智能补货、VMI寄售与电子招采', { page: lazy(() => import('./ScmVmiBiddingOps')) }),
      s('pipe-asset', '框架协议、涉水批件与管材召回', { page: lazy(() => import('./MaterialTraceContractOps')) }),
      s('purchase', '采购申请')] },
  { code: 'assess', name: '人员考核', icon: 'users', pic: 'user', section: 'asset_biz', desc: '人员档案、班组排班、证书、外委合同、月度考核',
    subs: [s('staff', '人员档案'), s('shifts', '班组排班'),
      s('certs', '证书管理'),
      s('contract-rural', '外委合同、扣款与农水考核', { page: lazy(() => import('./AssessContractRural')) }),
      s('hr-talent', '特种持证与防疲劳排班', { page: lazy(() => import('./HrCertRosterOps')) }),
      s('indicators', '考核指标'), s('score', '月度考核')] },
  { code: 'public', name: '公众服务', icon: 'headset', pic: 'chat', section: 'asset_biz', desc: '诉求受理、信息公开与开放日预约',
    subs: [s('appeal', '诉求受理', { from: '公众服务 › 公众诉求' }),
      s('disclose', '信息公开', { from: '公众服务 › 信息公开' }),
      s('openday', '开放日', { from: '公众服务 › 开放日' }),
      s('citizen-engage', '市民停水地图、电子账单与节水积分', { page: lazy(() => import('./CitizenEngageOps')) })] },
  { code: 'project', name: '工程建设与转固', icon: 'building', pic: 'plant', section: 'asset_biz', desc: '涉水工程立项、变更超概预警、进度款、竣工一键转固与集团合同法务防超付矩阵',
    subs: [s('lifecycle', '工程立项、变更与转固', { page: lazy(() => import('./ProjectLifecycle')) }),
      s('contract-legal', '集团合同法务与防超付矩阵', { page: lazy(() => import('./ContractLegalOps')) }),
      s('pipeline-ops', '管网开挖、打压闭水与 GIS 移交', { page: lazy(() => import('./PipelineConstructOps')) })] },
  { code: 'finance', name: '集团业财与绩效', icon: 'money', pic: 'trend', section: 'asset_biz', desc: '全面预算、吨水全成本、应收账龄、PPP特许经营保底调价、按效结算、峰谷电费与双碳绿电核算',
    subs: [s('budget-cost', '全面预算、吨水全成本与应收', { page: lazy(() => import('./FinanceBudgetCostOps')) }),
      s('ppp-concession', '特许经营保底与调价引擎', { page: lazy(() => import('./PppConcessionOps')) }),
      s('ops', '月度绩效扣款、峰谷电费与 PM 扫描', { page: lazy(() => import('./FinanceAssessOps')) }),
      s('carbon', '双碳核算与绿电核销', { page: lazy(() => import('./CarbonEnergyOps')) }),
      s('treasury-site', '集团司库与智慧工地劳务', { page: lazy(() => import('./GroupTreasurySiteOps')) }),
      s('group-audit', '三重一大、内审整改与阳光招采', { page: lazy(() => import('./GroupAuditLegalOps')) }),
      s('energy-vpp', '能源管理与虚拟电厂VPP', { page: lazy(() => import('./EnergyVppIsoOps')) }),
      s('esg-carbon', 'ISO 14064 碳盘查与年报审签', { page: lazy(() => import('./EsgCarbonAuditOps')) }),
      s('cap-finance', '专项债与公募 REITs 资金门禁', { page: lazy(() => import('./GroupCapitalReitsOps')) })] },
  // ---------------- 数字中台
  { code: 'data', name: '数据治理', icon: 'db', pic: 'db', section: 'platform', desc: '数据集成、资产血缘影响、质量调度与月报锁、指标版本、共享运维',
    subs: [s('integration', '数据集成'), s('asset', '数据资产'),
      s('quality', '数据质量'), s('metric', '指标语义'),
      s('lineage-lock', '血缘影响、质量调度与月报锁', { page: lazy(() => import('./DataGovernancePro')) }),
      s('data-asset-openapi', '数据资产入表与OpenAPI运营', { page: lazy(() => import('./DataAssetOpenApiOps')) }),
      s('share', '数据共享'), s('ops', '数据运维')] },
  { code: 'iot', name: '物联网', icon: 'cpu', pic: 'pump', section: 'platform', desc: '多协议网关解析、告警风暴抑制、物模型、设备、映射与三个率',
    subs: [s('overview', '接入总览'), s('gateway', '多协议网关与风暴抑制', { page: lazy(() => import('./IotGatewayOps')) }),
      s('product', '产品物模型'), s('device', '设备'), s('bind', '点位映射'),
      s('scada-ctrl', 'SCADA 四遥操作票与防误联锁', { page: lazy(() => import('./ScadaControlOps')) })] },
  { code: 'config', name: '基础配置', icon: 'sliders', pic: 'ai', section: 'platform', desc: '表单、流程、报表模板、AI 知识 RAG 切片审签与智能生成',
    subs: [s('forms', '表单设计'), s('flows', '流程配置'), s('reports', '报表模板'),
      s('dispatch-rules', '调度规则维护', { page: lazy(() => import('./DispatchRules')) }),
      s('ai-models', 'AI 模型与知识'),
      s('ai-collab', 'RAG 切片与 AI 审签协同', { page: lazy(() => import('./AiKnowledgeCollab')) }),
      s('ai-model-edge-kg', 'AI模型治理、边缘节点与知识图谱', { page: lazy(() => import('./AiModelEdgeKgOps')) }),
      s('ai-report', 'AI 智能报表'),
      s('ai-page', 'AI 页面生成')] },
  { code: 'system', name: '系统管理', icon: 'settings', pic: 'gear', section: 'platform', desc: '用户、角色权限、安全审计、微服务拓扑',
    subs: [s('users', '用户管理'), s('roles', '角色权限'), s('audit', '安全审计'),
      s('security-compliance', '危化品监管、信创验收与等保密评', { page: lazy(() => import('./SecurityComplianceOps')) }),
      s('microservices', '微服务拓扑', { page: lazy(() => import('./MicroservicesTopology')) })] },
]

export const bizMenu = code => BIZ_MENUS.find(m => m.code === code)
export const bizSub = (code, sub) => bizMenu(code)?.subs.find(x => x.code === sub)

// 旧子菜单平滑重定向（T47-04 / T48 / T51 两张皮收口）：保留额外 query 参数（如 ?id=12），缺省 tab 由目标补齐
export const SUB_REDIRECTS = {
  'safety/permits': '/biz/safety/hse-permits?tab=legacy',
  'assess/contracts': '/biz/assess/contract-rural?tab=contracts',
  'order/supply-dma': '/biz/supply/valve-sim?tab=dma&subTab=burst',
  'order/supply-meter': '/biz/supply/install-sec?tab=meter-sec',
  'supply/dma': '/biz/supply/valve-sim?tab=dma',
  'supply/meter': '/biz/supply/install-sec?tab=meter-sec',
  'material/sludge': '/biz/wwtp/sludge-resource?tab=manifests',
  'material/suppliers': '/biz/material/scm-bidding?tab=suppliers',
  'safety/levee': '/biz/hydro/dam-monitor?tab=levee',
  'public/supply-cis': '/biz/cis/hotline',
  'archive/drainage-cctv': '/biz/drainage/cctv',
  'archive/drainage-permit': '/biz/drainage/permit',
  'archive/pipe-gis': '/biz/drainage/pipe-gis',
  'report/rural': '/biz/rural/rural',
  'report/fault': '/biz/rural/fault',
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
