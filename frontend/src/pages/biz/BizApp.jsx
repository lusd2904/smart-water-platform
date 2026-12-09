// 业务系统（/biz/*）：浅色后台布局，整页可滚动，不套 ScreenFit。
// 左侧 12 组菜单（4 段）按 /api/biz/me 的 menus 过滤，页面内按钮按 buttons 控制；切换组织后 ver+1，各页自动重取。
// 菜单、子页与页面组件统一在 ./menu.js 注册（T22-0）。
import React, { Suspense, useEffect, useState } from 'react'
import { Navigate, useLocation, useNavigate, useParams, Routes, Route } from 'react-router-dom'
import { useApp } from '../../ctx'
import { biz, useLoad, BizProvider, useBiz, ToastHost, PromptHost, Select, Tag } from './kit'
import { BIZ_MENUS, SECTIONS, GROUP_PAGES, bizMenu } from './menu'
import './biz.css'

export { BIZ_MENUS }

export default function BizApp() {
  const meSt = useLoad(() => biz.get('/me'), [])
  const me = meSt.data
  if (!me) {
    return <div className="biz-root"><div className="biz-loading" style={{ paddingTop: 120 }}>
      {meSt.error ? <div className="biz-alert biz-err" style={{ display: 'inline-block' }}>业务系统身份加载失败：{meSt.error}</div> : '加载中…'}</div></div>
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

// 有 work 权限时默认 /biz/work/home，否则跳第一个可见菜单
function firstPath(me) {
  const m = BIZ_MENUS.find(x => (me.menus || []).includes(x.code))
  return m ? `/biz/${m.code}/${m.subs[0].code}` : '/biz/work/home'
}

function GroupIndex() {
  const { code } = useParams()
  const { search } = useLocation() // 保留 ?tab= 等参数，如 /biz/work?tab=todo
  const m = bizMenu(code)
  return <Navigate to={m ? `/biz/${code}/${m.subs[0].code}${search}` : '/biz'} replace />
}

function GroupPage() {
  const { code, sub } = useParams()
  const { menu } = useBiz()
  const m = bizMenu(code)
  const s = m?.subs.find(x => x.code === sub)
  if (!m || !s) return <div className="biz-alert biz-warn">页面不存在，请从左侧菜单进入。</div>
  if (!menu(code)) return <div className="biz-alert biz-err">当前角色无「{m.name}」菜单权限。</div>
  const G = s.page || GROUP_PAGES[code]
  return <>
    <div className="biz-crumb">业务系统 / {m.name} / <b>{s.name}</b></div>
    {s.wip || !G ? <Wip m={m} s={s} />
      : <Suspense fallback={<div className="biz-loading">加载中…</div>}><G sub={sub} key={sub} /></Suspense>}
  </>
}

// 迁入中的子页占位
function Wip({ m, s }) {
  return <div className="biz-wip">
    <div className="biz-wip-t">{m.name} · {s.name}</div>
    <div className="biz-muted">该功能正在从驾驶舱迁入业务系统，建设中。</div>
    {s.from && <div className="biz-muted">来源：{s.from}</div>}
  </div>
}

function TopBar() {
  const go = useNavigate()
  const { me } = useBiz()
  const { flat, orgId, setOrgId } = useApp() || {}
  const orgOpts = (flat || []).map(o => ({ v: String(o.id), n: (o.type === 'group' ? '【集团】' : o.type === 'plant' ? ' · ' : '【区域】') + o.name }))
  return <header className="biz-top">
    <span className="biz-top-back" onClick={() => go('/?tab=biz')}>⌂ 返回门户</span>
    <span className="biz-top-back" onClick={() => go('/')} title="回到驾驶舱">◎ 驾驶舱</span>
    <span className="biz-top-title">业务系统</span>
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
  const [open, setOpen] = useState({}) // 未手动展开/折叠的组：只展开当前组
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
  const isOpen = code => open[code] ?? code === cur
  return <nav className="biz-side">
    {SECTIONS.map(sec => {
      const ms = BIZ_MENUS.filter(m => m.section === sec.code && menu(m.code))
      if (!ms.length) return null
      return <div key={sec.code}>
        <div className="biz-side-sec">{sec.name}</div>
        {ms.map(m => <div key={m.code}>
          <div className={'biz-side-group' + (isOpen(m.code) ? '' : ' biz-closed') + (cur === m.code ? ' biz-cur' : '')}
            onClick={() => setOpen(o => ({ ...o, [m.code]: !isOpen(m.code) }))}>
            <span>{m.icon}</span>{m.name}<span className="biz-caret">▼</span></div>
          {isOpen(m.code) && m.subs.map(x => <div key={x.code} className={'biz-side-item' + (cur === m.code && curSub === x.code ? ' biz-on' : '')}
            onClick={() => go(`/biz/${m.code}/${x.code}`)}>{x.name}
            {x.wip && <span className="biz-side-wip">建设中</span>}
            {m.code === 'work' && x.code === 'messages' && unread > 0 && <span className="biz-badge">{unread > 99 ? '99+' : unread}</span>}</div>)}
        </div>)}
      </div>
    })}
  </nav>
}
