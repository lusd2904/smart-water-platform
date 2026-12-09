// 门户一级分组（T22-0）：驾驶舱 / 业务系统 / 公众门户
// - 驾驶舱：后端 nav 的全部一级项（ctx 已过滤 status=moved 的项），门户以环绕布局展示，大屏 1920×1080
// - 业务系统：/biz 浅色后台，12 组卡片按 4 段展示，卡片来自 pages/biz/menu.js（与侧栏同一份）
// - 公众门户：/open 免登录，新窗口打开
import { BIZ_MENUS, SECTIONS } from './pages/biz/menu'

export const BIZ_ITEMS = BIZ_MENUS.map(m => ({ code: m.code, name: m.name, icon: m.pic, path: `/biz/${m.code}`, desc: m.desc, section: m.section }))

const OPEN_ITEM = { code: 'open', name: '公众门户', icon: 'eye', path: '/open', desc: '免登录：出水水质公开、开放日预约、投诉提交', tag: '对外', external: true }

export function groupNav(nav = []) {
  return [
    { code: 'cockpit', name: '驾驶舱', en: 'COCKPIT', icon: 'cockpit', desc: '集团总览 · 供水 · 排水 · 污水厂 · 水利 · AI中枢', items: nav },
    { code: 'biz', name: '业务系统', en: 'BUSINESS SYSTEM', icon: 'report', desc: '录入 · 流转 · 审批 · 台账 · 档案 · 配置 · 管理', items: BIZ_ITEMS, sections: SECTIONS },
    { code: 'open', name: '公众门户', en: 'PUBLIC PORTAL', icon: 'eye', desc: '面向公众的免登录服务，新窗口打开', items: [OPEN_ITEM] },
  ]
}
