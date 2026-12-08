// 导航页一级导航分组（T17-0）：驾驶舱 / 业务办理 / 数据中台 / 公众服务
// - 驾驶舱：后端 nav 中除独立板块外的全部一级项（驾驶舱总览、供水、排水、污水厂、水利、AI…），在导航页以环绕布局展示
// - 数据中台、公众服务：后端 nav 中的独立一级项，导航页展示其二级模块卡片
// - 业务办理：/biz 浅色业务端，分组路径为前端约定（T17 按此实现路由）
export const STANDALONE = ['data', 'public']

export const BIZ_ITEMS = [
  { code: 'work', name: '我的工作', icon: 'layout', path: '/biz/work', desc: '待办、已办、我发起的、消息中心' },
  { code: 'report', name: '运行填报', icon: 'flask', path: '/biz/report', desc: '化验录入、运行日报、巡检记录' },
  { code: 'order', name: '工单任务', icon: 'tool', path: '/biz/order', desc: '工单办理流转、任务中心、超时督办' },
  { code: 'material', name: '物资采购', icon: 'report', path: '/biz/material', desc: '出入库、库存预警、采购审批、供应商' },
  { code: 'assess', name: '运维考核', icon: 'trend', path: '/biz/assess', desc: '外委合同、考核指标、月度考核评分' },
  { code: 'config', name: '基础配置', icon: 'gear', path: '/biz/config', desc: '表单设计、流程配置、报表模板' },
  { code: 'system', name: '系统管理', icon: 'shield', path: '/biz/system', desc: '组织、用户、角色权限、安全审计' },
]

const OPEN_ITEM = { code: 'open', name: '公众门户', icon: 'eye', path: '/open', desc: '免登录：出水水质公开、开放日预约、投诉提交', tag: '对外' }
const ICON_OF = { data: 'db', public: 'user' }

export function groupNav(nav = []) {
  const groups = [
    { code: 'cockpit', name: '驾驶舱', en: 'COCKPIT', icon: 'cockpit', desc: '集团总览 · 供水 · 排水 · 污水厂 · 水利 · AI', items: nav.filter(n => !STANDALONE.includes(n.code)) },
    { code: 'biz', name: '业务办理', en: 'BUSINESS', icon: 'report', desc: '一线日常录入与办理：填报、工单、物资、考核、配置', items: BIZ_ITEMS },
  ]
  for (const n of nav.filter(n => STANDALONE.includes(n.code))) {
    const off = n.status === 'reserved' || !n.children?.length
    const items = (n.children || []).map(c => ({ code: c.code, name: c.name, icon: c.icon, path: c.path, desc: c.desc, off }))
    if (n.code === 'public') items.push(OPEN_ITEM)
    groups.push({ code: n.code, name: n.name, en: (n.nameEn || '').toUpperCase(), icon: ICON_OF[n.code] || n.icon, desc: n.desc, items, off })
  }
  return groups
}
