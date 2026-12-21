import React, { useEffect, useMemo, useState } from 'react'
import { Link, Outlet, useNavigate, useParams } from 'react-router-dom'
import { BIZ_MENUS } from './menu'
import { biz, useBiz } from './kit'

export const SECTOR_APPS = [
  { code: 'supply', name: '供水', serviceId: 'supply', port: 18102, menuGroups: ['supply', 'order'], cockpitPath: '/cockpit/business', desc: '供水生产、管网与调度工作区' },
  { code: 'cis', name: '营销客服', serviceId: 'cis', port: 18103, menuGroups: ['cis', 'public'], cockpitPath: '/cockpit/business', desc: '营销营业、表务与客户服务工作区' },
  { code: 'wwtp', name: '污水与低碳', serviceId: 'wwtp', port: 18104, menuGroups: ['wwtp', 'report'], cockpitPath: '/cockpit/overview', desc: '污水工艺、运行填报与低碳工作区' },
  { code: 'drainage', name: '排水防涝', serviceId: 'drainage', port: 18105, menuGroups: ['drainage', 'archive', 'safety'], cockpitPath: '/cockpit/city-twin', desc: '排水养护、防汛与水环境工作区' },
  { code: 'hydro', name: '数字孪生水利', serviceId: 'hydro', port: 18106, menuGroups: ['hydro'], cockpitPath: '/cockpit/city-twin', desc: '水利四预、水库与河湖资源工作区' },
  { code: 'rural', name: '农村水务', serviceId: 'rural', port: 18107, menuGroups: ['rural', 'assess'], cockpitPath: '/cockpit/region', desc: '县域供水、农污与长效管护工作区' },
  { code: 'eam', name: '设备与供应链', serviceId: 'eam-scm', port: 18108, menuGroups: ['equip', 'material'], cockpitPath: '/cockpit/project', desc: '设备资产、备件与供应链工作区' },
  { code: 'hse', name: '安全与环保合规', serviceId: 'hse-env', port: 18109, menuGroups: ['safety', 'report'], cockpitPath: '/cockpit/safety', desc: '安全应急、环保与合规工作区' },
  { code: 'finance', name: '工程与业财', serviceId: 'finance-proj', port: 18110, menuGroups: ['finance', 'project'], cockpitPath: '/cockpit/project', desc: '工程建设、合同与集团业财工作区' },
  { code: 'platform', name: '数字中台', serviceId: 'dataplatform', port: 18111, menuGroups: ['data', 'iot', 'config', 'system'], cockpitPath: '/cockpit/overview', desc: '数据治理、物联网与平台配置工作区' },
]

export default function SectorWorkspaceShell({ sector: sectorProp }) {
  const params = useParams()
  const navigate = useNavigate()
  const context = useBiz() || {}
  const [loadedMe, setLoadedMe] = useState(null)
  useEffect(() => {
    if (context.me) return undefined
    let alive = true
    biz.get('/me').then(me => { if (alive) setLoadedMe(me) }).catch(() => { if (alive) setLoadedMe({ menus: [] }) })
    return () => { alive = false }
  }, [context.me])
  const me = context.me || loadedMe
  const code = typeof sectorProp === 'string' ? sectorProp : sectorProp?.code || params.sector || params.code
  const sector = useMemo(() => SECTOR_APPS.find(item => item.code === code) || SECTOR_APPS[0], [code])
  const groups = useMemo(() => {
    const allowed = new Set(me?.menus || [])
    return BIZ_MENUS.filter(menu => sector.menuGroups.includes(menu.code) && allowed.has(menu.code))
  }, [me, sector])
  return <div style={{ minHeight: '100%', display: 'grid', gridTemplateRows: 'auto 1fr', background: '#f5f8fc', color: '#243b53' }}>
    <header style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 14, padding: '13px 20px', background: '#fff', borderBottom: '1px solid #d9e2ec' }}>
      <div style={{ minWidth: 180, flex: 1 }}><div style={{ color: '#102a43', fontSize: 19, fontWeight: 700 }}>{sector.name}独立工作区</div><div style={{ marginTop: 3, color: '#627d98', fontSize: 12 }}>{sector.desc}</div></div>
      <span style={{ padding: '6px 10px', borderRadius: 18, color: '#0b5394', background: '#e6f4ff', fontSize: 13 }}>微服务 {sector.serviceId} · 端口 {sector.port}</span>
      <a href={sector.cockpitPath} style={{ color: '#1769aa', textDecoration: 'none', padding: '8px 10px', border: '1px solid #b6d4f0', borderRadius: 7 }}>直达同域驾驶舱</a>
      <label style={{ display: 'flex', alignItems: 'center', gap: 7, fontSize: 13 }}>切换板块
        <select aria-label="切换业务板块" value={sector.code} onChange={event => navigate('/biz/sector/' + event.target.value)} style={{ padding: '7px 9px', border: '1px solid #bcccdc', borderRadius: 6, background: '#fff' }}>
          {SECTOR_APPS.map(app => <option key={app.code} value={app.code}>{app.name}</option>)}
        </select>
      </label>
      <Link to="/biz/work/home" style={{ color: '#334e68', textDecoration: 'none', padding: '8px 10px', border: '1px solid #bcccdc', borderRadius: 7 }}>返回全量集团工作台</Link>
    </header>
    <div style={{ minHeight: 0, display: 'grid', gridTemplateColumns: '240px minmax(0,1fr)' }}>
      <aside aria-label={sector.name + '专属导航'} style={{ padding: 14, background: '#fff', borderRight: '1px solid #d9e2ec' }}>
        <div style={{ margin: '3px 8px 12px', color: '#829ab1', fontSize: 12, letterSpacing: 1 }}>板块导航</div>
        {!me && <div style={{ color: '#627d98', padding: 9 }}>正在读取当前用户权限…</div>}
        {me && groups.length === 0 && <div role="status" style={{ padding: 10, color: '#627d98', background: '#f5f8fc', borderRadius: 7 }}>当前角色暂无此板块菜单权限。</div>}
        {groups.map(menu => <section key={menu.code} style={{ marginBottom: 13 }}>
          <div style={{ padding: '7px 9px', color: '#334e68', fontWeight: 700, fontSize: 13 }}>{menu.name}</div>
          {menu.subs.map(sub => <Link key={sub.code} to={'/biz/' + menu.code + '/' + sub.code} style={{ display: 'block', padding: '7px 10px 7px 18px', color: '#486581', textDecoration: 'none', borderRadius: 6, fontSize: 13 }}>{sub.name}</Link>)}
        </section>)}
      </aside>
      <main style={{ minWidth: 0, padding: 20 }}><Outlet /></main>
    </div>
  </div>
}
