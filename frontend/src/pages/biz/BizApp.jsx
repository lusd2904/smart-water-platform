// PC 业务办理端（/biz/*）：浅色后台布局，整页可滚动，不套 ScreenFit。
// 左侧 7 组菜单按 /api/biz/me 的 menus 过滤，页面内按钮按 buttons 控制；切换组织后 ver+1，各页自动重取。
import React, { Suspense, lazy, useEffect, useState } from 'react'
import { Navigate, useLocation, useNavigate, useParams, Routes, Route } from 'react-router-dom'
import { useApp } from '../../ctx'
import { biz, useLoad, BizProvider, useBiz, ToastHost, PromptHost, Select, Tag } from './kit'
import './biz.css'

const groups = {
  work: lazy(() => import('./Work')),
  report: lazy(() => import('./Report')),
  order: lazy(() => import('./Order')),
  material: lazy(() => import('./Material')),
  assess: lazy(() => import('./Assess')),
  config: lazy(() => import('./Config')),
  system: lazy(() => import('./System')),
}

// 菜单目录：code 与后端 bizMenus 一致；子页走 /biz/<code>/<sub>
export const BIZ_MENUS = [
  { code: 'work', name: '我的工作', icon: '☑', subs: [['home', '工作台'], ['messages', '消息中心']] },
  { code: 'report', name: '运行填报', icon: '✎', subs: [['lab', '化验录入'], ['daily', '运行日报'], ['inspect', '巡检记录']] },
  { code: 'order', name: '工单任务', icon: '⚙', subs: [['workorders', '工单中心'], ['tasks', '任务中心'], ['overdue', '超时督办'], ['templates', '周期任务模板']] },
  { code: 'material', name: '物资采购', icon: '▤', subs: [['stock', '库存台账'], ['txns', '出入库流水'], ['purchase', '采购申请'], ['suppliers', '供应商档案']] },
  { code: 'assess', name: '运维考核', icon: '★', subs: [['contracts', '外委合同'], ['indicators', '考核指标'], ['score', '月度考核']] },
  { code: 'config', name: '基础配置', icon: '⚒', subs: [['forms', '表单设计'], ['flows', '流程配置'], ['reports', '报表模板']] },
  { code: 'system', name: '系统管理', icon: '⚑', subs: [['users', '用户管理'], ['roles', '角色权限'], ['audit', '安全审计']] },
]

export default function BizApp() {
  const meSt = useLoad(() => biz.get('/me'), [])
  const me = meSt.data
  if (!me) {
    return <div className="biz-root"><div className="biz-loading" style={{ paddingTop: 120 }}>
      {meSt.error ? <div className="biz-alert biz-err" style={{ display: 'inline-block' }}>业务端身份加载失败：{meSt.error}</div> : '加载中…'}</div></div>
  }
  return <BizProvider me={me} reloadMe={meSt.reload}>
    <div className="biz-root">
      <TopBar />
      <div className="biz-body">
        <SideMenu />
        <main className="biz-main">
          <Routes>
            <Route index element={<Navigate to={firstPath(me)} replace />} />
            <Route path=":code" element={<GroupIndex />} />
            <Route path=":code/:sub" element={<GroupPage />} />
          </Routes>
        </main>
      </div>
      <ToastHost /><PromptHost />
    </div>
  </BizProvider>
}

// 有 work 权限时默认 /biz/work，否则跳第一个可见菜单
function firstPath(me) {
  const m = BIZ_MENUS.find(x => (me.menus || []).includes(x.code))
  return m ? `/biz/${m.code}/${m.subs[0][0]}` : '/biz/work/home'
}

function GroupIndex() {
  const { code } = useParams()
  const { search } = useLocation() // 保留 ?tab= 等参数，如 /biz/work?tab=todo
  const m = BIZ_MENUS.find(x => x.code === code)
  return <Navigate to={m ? `/biz/${code}/${m.subs[0][0]}${search}` : '/biz'} replace />
}

function GroupPage() {
  const { code, sub } = useParams()
  const { menu } = useBiz()
  const m = BIZ_MENUS.find(x => x.code === code)
  const s = m?.subs.find(x => x[0] === sub)
  if (!m || !s) return <div className="biz-alert biz-warn">页面不存在，请从左侧菜单进入。</div>
  if (!menu(code)) return <div className="biz-alert biz-err">当前角色无「{m.name}」菜单权限。</div>
  const G = groups[code]
  return <>
    <div className="biz-crumb">业务办理 / {m.name} / <b>{s[1]}</b></div>
    <Suspense fallback={<div className="biz-loading">加载中…</div>}><G sub={sub} key={sub} /></Suspense>
  </>
}

function TopBar() {
  const go = useNavigate()
  const { me } = useBiz()
  const { flat, orgId, setOrgId } = useApp() || {}
  const orgOpts = (flat || []).map(o => ({ v: String(o.id), n: (o.type === 'group' ? '【集团】' : o.type === 'plant' ? '　· ' : '【区域】') + o.name }))
  return <header className="biz-top">
    <span className="biz-top-back" onClick={() => go('/?tab=biz')}>⌂ 返回门户</span>
    <span className="biz-top-title">业务办理</span>
    <div className="biz-top-right">
      <span className="biz-muted">组织</span>
      <Select value={String(orgId || '')} onChange={v => setOrgId(v)} options={orgOpts} style={{ minWidth: 200 }} />
      <span className="biz-top-user">{me.user?.name || me.user?.username}</span>
      <Tag c={me.label === 'admin' ? 'purple' : me.label === 'jituan' ? 'red' : me.label === 'quyu' ? 'orange' : me.label === 'jinhu' ? 'blue' : 'green'}>{me.labelName || me.roleName}</Tag>
      <span className="biz-top-back" onClick={() => { localStorage.clear(); go('/login') }}>退出</span>
    </div>
  </header>
}

function SideMenu() {
  const { me, menu } = useBiz()
  const { ver } = useApp() || {}
  const go = useNavigate()
  const loc = useLocation()
  const [closed, setClosed] = useState({})
  const [unread, setUnread] = useState(0)
  const hasWork = menu('work')
  useEffect(() => {
    if (!hasWork) return
    let alive = true
    const f = () => biz.get('/work/messages', { unread: 1, size: 1 }).then(d => alive && setUnread(d?.unread || 0)).catch(() => {})
    f(); const t = setInterval(f, 60000)
    window.addEventListener('biz-msg-changed', f)
    return () => { alive = false; clearInterval(t); window.removeEventListener('biz-msg-changed', f) }
  }, [hasWork, ver, me])
  const [, , cur, curSub] = loc.pathname.split('/')
  return <nav className="biz-side">
    {BIZ_MENUS.filter(m => menu(m.code)).map(m => <div key={m.code}>
      <div className={'biz-side-group' + (closed[m.code] ? ' biz-closed' : '')} onClick={() => setClosed(c => ({ ...c, [m.code]: !c[m.code] }))}>
        <span>{m.icon}</span>{m.name}<span className="biz-caret">▼</span></div>
      {!closed[m.code] && m.subs.map(([k, n]) => <div key={k} className={'biz-side-item' + (cur === m.code && curSub === k ? ' biz-on' : '')}
        onClick={() => go(`/biz/${m.code}/${k}`)}>{n}
        {m.code === 'work' && k === 'messages' && unread > 0 && <span className="biz-badge">{unread > 99 ? '99+' : unread}</span>}</div>)}
    </div>)}
  </nav>
}
