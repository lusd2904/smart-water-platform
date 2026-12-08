import React, { useEffect, useState } from 'react'
import { NavLink, useNavigate, useParams } from 'react-router-dom'
import { useApp } from '../ctx'
import { api } from '../api'
import { STANDALONE } from '../navGroups'

// 业务页统一框架：顶栏（标题/组织切换/工作台/用户）+ 二级导航
export default function Layout({ children }) {
  const { nav1 } = useParams()
  const { me, flat, org, setOrgId, nav, ver } = useApp()
  const go = useNavigate()
  const [now, setNow] = useState(new Date())
  const [todo, setTodo] = useState(0)
  useEffect(() => { const t = setInterval(() => setNow(new Date()), 1000); return () => clearInterval(t) }, [])
  useEffect(() => { api.alarms({ status: 'open' }).then(r => setTodo(r.total)).catch(() => {}) }, [ver])
  const first = nav.find(n => n.code === nav1)
  // 顶栏标题：集团驾驶舱为“驾驶舱总览”，其余板块为“<板块>驾驶舱”（如 污水厂驾驶舱、排水驾驶舱）
  const isCockpit = first?.code === 'cockpit'
  const title = first ? (isCockpit ? '驾驶舱总览' : `${first.name}驾驶舱`) : '智慧水务AI综合管控平台'
  const en = first ? (isCockpit ? 'COCKPIT OVERVIEW' : `${(first.nameEn || '').toUpperCase()} COCKPIT`) : 'SMART WATER · AI INTEGRATED CONTROL PLATFORM'
  const opt = n => <option key={n.code} value={n.code} disabled={n.status === 'reserved' || !n.children?.length}>
    {n.code === 'cockpit' ? '驾驶舱总览' : n.name}{n.status === 'reserved' ? '（建设中）' : ''}</option>
  return <>
    <div className="topbar">
      <div className="t">{title}</div>
      <div className="st">{en}</div>
      <div className="deco" />
      <div className="left">
        <button className="tb-btn" onClick={() => go('/')}>⌂ 门户</button>
        {/* 板块较多，平铺按钮会压到居中标题，改为下拉切换；按导航页一级分组（驾驶舱 / 数据中台 / 公众服务） */}
        <select className="tb-sel" value={nav1 || ''} title="切换板块"
          onChange={e => { const c = nav.find(n => n.code === e.target.value)?.children?.[0]; c && go(c.path) }}>
          {!first && <option value="">切换板块</option>}
          <optgroup label="驾驶舱">{nav.filter(n => !STANDALONE.includes(n.code)).map(opt)}</optgroup>
          {nav.filter(n => STANDALONE.includes(n.code)).map(opt)}
        </select>
      </div>
      <div className="right">
        <span className="num" style={{ color: '#8fd0ff', fontSize: 16 }}>{now.toLocaleString('zh-CN', { hour12: false })}</span>
        <select className="tb-sel" value={org?.id || ''} onChange={e => setOrgId(e.target.value)}>
          {flat.map(o => <option key={o.id} value={o.id}>{'　'.repeat(o.path.split('/').length - 3 - (me ? me.rootOrg.path.split('/').length - 3 : 0))}{o.name}</option>)}
        </select>
        <button className="tb-btn" onClick={() => go('/workbench')}>统一工作台{todo > 0 && <span className="badge">{todo}</span>}</button>
        <button className="tb-btn" onClick={() => { localStorage.clear(); go('/login') }}>{me?.user?.name || '用户'} · 退出</button>
      </div>
    </div>
    {first && <div className="subnav">{first.children?.map(c =>
      <NavLink key={c.code} to={c.path}>{c.name}{c.aiModels > 0 && <span className="n">AI·{c.aiModels}</span>}</NavLink>)}</div>}
    <div className="page" key={ver}>{children}</div>
  </>
}

export function Building({ name }) {
  return <div style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center', flexDirection: 'column', gap: 16 }}>
    <div style={{ fontSize: 30, color: '#7fd4ff', letterSpacing: 4 }}>{name}</div>
    <div className="muted">该模块属于后续期次，正在建设中</div></div>
}
