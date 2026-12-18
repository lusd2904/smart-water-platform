// 门户一级分组（T22-0）：驾驶舱 / 业务系统 / 公众门户
// - 驾驶舱：后端 nav 的全部一级项（ctx 已过滤 status=moved 的项），门户以环绕布局展示，大屏 1920×1080
// - 业务系统：/biz 浅色后台，12 组卡片按 4 段展示，卡片来自 pages/biz/menu.js（与侧栏同一份）
// - 公众门户：/open 免登录，新窗口打开
import { BIZ_MENUS, SECTIONS } from './pages/biz/menu'

export const BIZ_ITEMS = BIZ_MENUS.map(m => ({ code: m.code, name: m.name, icon: m.pic, path: `/biz/${m.code}`, desc: m.desc, section: m.section }))

const OPEN_ITEM = { code: 'open', name: '公众门户', icon: 'eye', path: '/open', desc: '免登录：出厂/末梢水质月报、停水抢修公告、报装/96xxx进度查询、开放日与投诉', tag: '对外', external: true }
const MOBILE_ITEM = { code: 'mobile', name: '移动外勤端（H5）', icon: 'phone', path: '/m', desc: '手机自适应：扫码查档、巡检打卡、工单快办、隐患随手拍与弱网离线同步', tag: '移动端' }

export function groupNav(nav = []) {
  return [
    { code: 'cockpit', name: '驾驶舱', en: 'COCKPIT', icon: 'cockpit', desc: '集团总览 · 供水 · 排水 · 污水厂 · 水利 · AI中枢', items: nav },
    { code: 'biz', name: '业务系统', en: 'BUSINESS SYSTEM', icon: 'report', desc: '录入 · 流转 · 审批 · 台账 · 档案 · 配置 · 管理', items: BIZ_ITEMS, sections: SECTIONS },
    { code: 'open', name: '公众与移动端', en: 'PUBLIC & MOBILE', icon: 'eye', desc: '免登录公众门户与一线移动外勤 H5 工作台', items: [OPEN_ITEM, MOBILE_ITEM] },
  ]
}
